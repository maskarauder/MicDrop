// SPDX-License-Identifier: MPL-2.0
#include "audio_hub.h"
#include "../platform/windows/capture_timing.h"

#include <algorithm>
#include <array>
#include <atomic>
#include <chrono>
#include <cmath>
#include <cstdio>
#include <cstring>
#include <limits>
#include <mutex>
#include <string>
#include <thread>
#include <vector>

namespace {

using micdrop::BridgeClient;
using micdrop::BridgeRegistry;
using micdrop::CaptureClient;
using micdrop::CaptureRegistry;
using micdrop::SoftClip;

template <typename Pred>
bool WaitFor(Pred&& pred, int timeout_ms = 3000) {
  const auto deadline = std::chrono::steady_clock::now() + std::chrono::milliseconds(timeout_ms);
  while (std::chrono::steady_clock::now() < deadline) {
    if (pred()) return true;
    std::this_thread::sleep_for(std::chrono::milliseconds(5));
  }
  return pred();
}

bool Near(float a, float b, float eps = 1e-4f) { return std::fabs(a - b) <= eps; }

int TestSoftClip() {
  if (SoftClip(std::numeric_limits<float>::quiet_NaN()) != 0.0f) return 1;
  if (SoftClip(std::numeric_limits<float>::infinity()) != 0.0f) return 1;
  if (SoftClip(-std::numeric_limits<float>::infinity()) != 0.0f) return 1;
  for (float v : {0.0f, 0.25f, -0.25f, 0.85f, -0.85f}) {
    if (SoftClip(v) != v) return 2;
  }
  const float hi = SoftClip(1.7f);
  if (!(hi > 0.85f && hi <= 1.0f)) return 3;
  if (!Near(SoftClip(-1.7f), -hi)) return 4;
  if (!(SoftClip(10.0f) <= 1.0f && SoftClip(-10.0f) >= -1.0f)) return 5;
  if (!(SoftClip(1.2f) < SoftClip(2.0f))) return 6;
  return 0;
}

struct FakeCaptureClient : CaptureClient {
  bool reject_format = false;
  std::atomic<int> format_calls{0};
  std::atomic<int> sample_calls{0};
  std::atomic<int> fail_calls{0};
  std::atomic<int16_t> last_left{0};

  bool OnCaptureFormat(const char* /*device_id*/, uint32_t rate, uint32_t channels) override {
    if (rate != 48000 || channels != 2) return false;
    ++format_calls;
    return !reject_format;
  }
  void OnCaptureSamples(const int16_t* samples) override {
    last_left.store(samples[0], std::memory_order_release);
    ++sample_calls;
  }
  void OnCaptureFailed() override { ++fail_calls; }
};

int TestEndpointIdentity() {
  // The duplex guard and the capture registry must agree on endpoint identity.
  for (const char* id : {"Output", "output", "Other"}) {
    const bool same = micdrop::SameEndpointId("Output", id);
    const bool shared = micdrop::NormalizeEndpointKey("Output") == micdrop::NormalizeEndpointKey(id);
    if (same != shared) return 1;
  }
#ifdef _WIN32
  if (!micdrop::SameEndpointId("Output", "output")) return 2;
#else
  if (micdrop::SameEndpointId("Output", "output")) return 2;
#endif
  return 0;
}

// Four 2.5 ms slices fill exactly one output block. A missing timestamp
// must preserve its partial audio, while a measured jump must discard it.
int TestCaptureContinuity() {
  for (bool real_gap : {false, true}) {
    FakeCaptureClient client;
    auto feed = [real_gap](const char*, mdw_cancel*, const std::atomic<bool>&, void* ctx,
                           mdw_format_sink format, mdw_packet_sink packet, mdw_error*) {
      mdw_report report{};
      report.sample_rate = 48000;
      report.channels = 2;
      report.channel_mask = 3;
      if (format(ctx, &report) != 0) return 1;
      micdrop::pcm::Positions positions;
      std::array<float, 240> stereo{};
      for (uint32_t i = 0; i < 4; ++i) {
        stereo.fill(0.125f * static_cast<float>(i + 1));
        const double start = 120.0 * i + (real_gap && i >= 2 ? 120.0 : 0.0);
        const auto flags = micdrop::pcm::sample_time_flags(
            report, positions, real_gap || i != 1, start, i, 120);
        ++report.packets;
        if (packet(ctx, stereo.data(), 120, flags) != 0) return 1;
      }
      return 2;
    };
    micdrop::CaptureHub hub("synthetic", feed, [] {});
    if (hub.Attach(&client) != micdrop::HubAttachResult::kAttached || !hub.Start()) return 1;
    hub.StopAndJoin();
    if (client.fail_calls != 0 || client.format_calls != 1) return 2;
    if (client.sample_calls != (real_gap ? 0 : 1)) return 3;
    if (!real_gap && client.last_left != 4096) return 4;
  }
  return 0;
}

// The adapter keeps a short filter history even after delivering a complete
// block. A discontinuity must drop both that history and any partial input.
int TestResampledGap() {
  struct Client : FakeCaptureClient {
    std::array<std::array<int16_t, 960>, 3> blocks{};
    bool OnCaptureFormat(const char*, uint32_t, uint32_t channels) override { return channels == 2; }
    void OnCaptureSamples(const int16_t* samples) override {
      const auto index = static_cast<size_t>(sample_calls++);
      if (index < blocks.size()) std::copy_n(samples, 960, blocks[index].begin());
    }
  };
  for (uint32_t rate : {8000u, 44100u, 48000u, 96000u}) {
    for (uint32_t flag : {0u, 1u, 4u}) {
      Client client;
      auto feed = [rate, flag](const char*, mdw_cancel*, const std::atomic<bool>&, void* ctx,
                              mdw_format_sink format, mdw_packet_sink packet, mdw_error*) {
        mdw_report report{};
        report.sample_rate = rate;
        report.channels = 2;
        report.channel_mask = 3;
        if (format(ctx, &report) != 0) return 1;
        const uint32_t frames = rate / 100;
        std::array<float, 1920> input{};
        input.fill(0.5f);
        if (packet(ctx, input.data(), frames, 0) != 0) return 1;
        if (flag == 1 && packet(ctx, input.data(), frames / 2, 0) != 0) return 1;
        input.fill(0);
        if (packet(ctx, input.data(), frames, flag) != 0) return 1;
        input.fill(-0.25f);
        return packet(ctx, input.data(), frames, 0) == 0 ? 2 : 1;
      };
      micdrop::CaptureHub hub("synthetic", feed, [] {});
      if (hub.Attach(&client) != micdrop::HubAttachResult::kAttached || !hub.Start()) return 1;
      hub.StopAndJoin();
      if (client.fail_calls != 0 || client.sample_calls != 3) return 2;
      if (client.blocks[0].back() <= 0 || client.blocks[2].back() >= 0) return 3;
      const auto& silent = client.blocks[1];
      const bool has_tail = std::any_of(silent.begin(), silent.end(), [](int16_t x) { return x != 0; });
      // A timestamp error alone (4) must leave continuous resampling intact.
      if (has_tail != (flag != 1 && rate != 48000)) return 4;
    }
  }
  return 0;
}

// A late join or Undeafen must not receive an older partial block or its
// resampling tail. The other listener keeps every sample and both keep cadence.
int TestCaptureBoundary() {
  struct Listener : FakeCaptureClient {
    std::array<std::array<int16_t, 960>, 4> blocks{};
    bool OnCaptureFormat(const char*, uint32_t, uint32_t channels) override { return channels == 2; }
    void OnCaptureSamples(const int16_t* samples) override {
      const auto index = static_cast<size_t>(sample_calls++);
      if (index < blocks.size()) std::copy_n(samples, 960, blocks[index].begin());
    }
  };
  for (uint32_t rate : {8000u, 44100u, 48000u, 96000u}) {
    for (bool partial : {false, true}) {
      for (bool gap : {false, true}) {
        Listener active, resumed, joined;
        auto feed = [&](const char*, mdw_cancel*, const std::atomic<bool>&, void* ctx,
                        mdw_format_sink format, mdw_packet_sink packet, mdw_error*) {
          mdw_report report{};
          report.sample_rate = rate;
          report.channels = 2;
          report.channel_mask = 3;
          if (format(ctx, &report) != 0) return 1;
          const uint32_t frames = rate / 100;
          const uint32_t prefix = partial ? frames - 1 : 0;
          std::array<float, 1920> input{};
          input.fill(0.5f);
          if (packet(ctx, input.data(), frames, 0) != 0 ||
              packet(ctx, input.data(), prefix, 0) != 0) return 1;
          auto& hub = *static_cast<micdrop::CaptureHub*>(ctx);
          if (hub.Attach(&joined) != micdrop::HubAttachResult::kAttached) return 1;
          hub.ResumeAfterDeafen(&resumed);
          input.fill(-0.25f);
          if (packet(ctx, input.data(), gap ? frames : frames - prefix, gap ? 1 : 0) != 0 ||
              packet(ctx, input.data(), frames, 0) != 0 || packet(ctx, input.data(), frames, 0) != 0) return 1;
          return 2;
        };
        micdrop::CaptureHub hub("synthetic", feed, [] {});
        if (hub.Attach(&active) != micdrop::HubAttachResult::kAttached ||
            hub.Attach(&resumed) != micdrop::HubAttachResult::kAttached || !hub.Start()) return 1;
        hub.StopAndJoin();
        if (active.sample_calls != 4 || resumed.sample_calls != 4 || joined.sample_calls != 3 ||
            active.fail_calls || resumed.fail_calls || joined.fail_calls) return 2;
        if (active.blocks[0].back() <= 0 || active.blocks[2].back() >= 0 ||
            active.blocks[3].back() >= 0) return 3;
        if ((!partial || gap) && active.blocks[1].back() >= 0) return 4;
        if (partial && !gap && active.blocks[1].front() <= 0) return 4;
        const size_t held = gap ? 0 : (partial ? 1 : 0) + (rate == 48000 ? 0 : 1);
        const std::array<int16_t, 960> silent{};
        for (size_t i = 0; i < 3; ++i) {
          const auto& expected = i < held ? silent : active.blocks[i + 1];
          if (resumed.blocks[i + 1] != expected || joined.blocks[i] != expected) return 5;
        }
      }
    }
  }
  return 0;
}

int TestCaptureHub() {
  std::atomic<int> starts{0};
  std::atomic<bool> fail_next{false};
  std::atomic<bool> allow_fail_exit{false};
  std::atomic<bool> emit_packet{false};

  CaptureRegistry registry([&](const char* /*endpoint*/, mdw_cancel* /*cancel*/,
                               const std::atomic<bool>& cancelled, void* ctx,
                               mdw_format_sink format, mdw_packet_sink packet, mdw_error* /*err*/) -> int {
    ++starts;
    if (fail_next.exchange(false)) {
      while (!allow_fail_exit.load() && !cancelled.load()) {
        std::this_thread::sleep_for(std::chrono::milliseconds(5));
      }
      return 1;
    }
    mdw_report rep{};
    std::snprintf(rep.device.id, sizeof(rep.device.id), "%s", "resolved-speaker");
    rep.sample_rate = 48000;
    rep.channels = 2;
    rep.channel_mask = 3;
    if (format(ctx, &rep) != 0) return 1;
    std::vector<float> buf(960, 0.25f);
    while (!cancelled.load(std::memory_order_acquire)) {
      if (emit_packet.exchange(false)) {
        if (packet(ctx, buf.data(), 480, 0) != 0) return 1;
      } else {
        std::this_thread::sleep_for(std::chrono::milliseconds(5));
      }
    }
    return 2;
  });

  FakeCaptureClient c1, c2, conflict;
  conflict.reject_format = true;

  auto h1 = registry.Attach("Speaker-A", &c1);
  if (!h1 || !WaitFor([&] { return c1.format_calls.load() == 1; })) return 10;
#ifdef _WIN32
  auto h2 = registry.Attach("speaker-a", &c2);
#else
  auto h2 = registry.Attach("Speaker-A", &c2);
#endif
  if (!h2 || h1.get() != h2.get() || starts.load() != 1 || c2.format_calls.load() != 1) return 11;

  // Feedback-loop rejection fails only the conflicting client, not the shared hub.
  auto hc = registry.Attach("Speaker-A", &conflict);
  if (hc != nullptr || conflict.fail_calls.load() != 1 || c1.fail_calls.load() != 0 ||
      c2.fail_calls.load() != 0 || starts.load() != 1) {
    return 12;
  }

  // Fan-out delivers the same 10 ms stereo block to both clients.
  emit_packet.store(true);
  if (!WaitFor([&] { return c1.sample_calls.load() == 1 && c2.sample_calls.load() == 1; })) return 13;
  if (c1.last_left.load() != c2.last_left.load() || c1.last_left.load() == 0) return 14;

  // Detaching both stops the runner; a new attach restarts it.
  registry.Detach(h1, &c1);
  registry.Detach(h2, &c2);

  // Failure triggers OnCaptureFailed and allows a replacement attach before old client detaches.
  FakeCaptureClient c3, c4;
  fail_next.store(true);
  auto h3 = registry.Attach("Speaker-A", &c3);
  if (!h3 || !WaitFor([&] { return starts.load() == 2; })) return 15;
  allow_fail_exit.store(true);
  if (!WaitFor([&] { return c3.fail_calls.load() == 1; })) return 16;

  auto h4 = registry.Attach("Speaker-A", &c4);
  if (!h4 || h4.get() == h3.get() ||
      !WaitFor([&] { return c4.format_calls.load() == 1; }) || starts.load() != 3) {
    return 17;
  }
  registry.Detach(h3, &c3);
  emit_packet.store(true);
  if (!WaitFor([&] { return c4.sample_calls.load() == 1; })) return 18;
  registry.Detach(h4, &c4);
  return 0;
}

struct FakeBridgeClient : BridgeClient {
  std::atomic<float> value{0.0f};
  std::atomic<bool> fail_pull{false};
  std::atomic<int> pulls{0};
  std::atomic<uint64_t> last_gate{UINT64_MAX};
  std::atomic<uint64_t> last_applied_gate{UINT64_MAX};
  std::atomic<uint64_t> last_applied_rev{0};
  std::atomic<int> errors{0};
  std::atomic<int32_t> last_hr{0};
  std::atomic<int> statuses{0};
  std::mutex err_mu;
  std::string last_op;

  bool PullBridge(float* stereo, uint32_t frames, uint64_t gate) override {
    ++pulls;
    last_gate.store(gate, std::memory_order_release);
    if (fail_pull.load(std::memory_order_acquire)) return false;
    const float v = ((gate & 1) != 0) ? value.load(std::memory_order_acquire) : 0.0f;
    std::fill_n(stereo, static_cast<size_t>(frames) * 2, v);
    return true;
  }
  void OnBridgeStatus(const mdw_bridge_report* /*report*/) override { ++statuses; }
  void OnBridgeApplied(uint64_t pulled_gate, uint64_t mixer_revision) override {
    if (pulled_gate != UINT64_MAX) last_applied_gate.store(pulled_gate, std::memory_order_release);
    last_applied_rev.store(mixer_revision, std::memory_order_release);
  }
  void OnBridgeError(int32_t hresult, const char* operation) override {
    last_hr.store(hresult, std::memory_order_release);
    {
      std::lock_guard g(err_mu);
      last_op = operation ? operation : "";
    }
    ++errors;
  }
};

int TestBridgeMixer() {
  std::atomic<int> starts{0};
  std::atomic<int> flushes{0};
  std::atomic<bool> fail_next{false};
  std::atomic<int> pull_seq{0};
  std::atomic<int> pull_done{0};
  std::mutex out_mu;
  std::vector<float> last_out(960, 0.0f);

  BridgeRegistry registry([&](const char* /*endpoint*/, mdw_cancel* /*cancel*/,
                              const std::atomic<bool>& cancelled, void* ctx,
                              mdw_bridge_pull pull, mdw_bridge_gate gate,
                              mdw_bridge_applied applied, mdw_bridge_status status,
                              mdw_error* err) -> int {
    ++starts;
    if (fail_next.exchange(false)) {
      err->hresult = -12345;
      std::snprintf(err->message, sizeof(err->message), "%s", "simulated cable loss");
      return 1;
    }
    uint64_t rev = gate(ctx);
    ++flushes;
    applied(ctx, rev);
    mdw_bridge_report rep{};
    rep.buffer_frames = 480;
    rep.mix_rate = 48000;
    rep.mix_channels = 2;
    status(ctx, &rep);

    // The driver can already be waiting for a pull after the initial flush.
    // Only skip requests the previous runner actually completed.
    int seen_seq = pull_done.load(std::memory_order_acquire);
    std::vector<float> local(960, 0.0f);
    while (!cancelled.load(std::memory_order_acquire)) {
      const uint64_t cur = gate(ctx);
      if (cur != rev) {
        rev = cur;
        ++flushes;
        applied(ctx, rev);
      }
      const int target = pull_seq.load(std::memory_order_acquire);
      if (target != seen_seq) {
        seen_seq = target;
        if (pull(ctx, local.data(), 480) != 0) return 1;
        {
          std::lock_guard g(out_mu);
          last_out = local;
        }
        pull_done.store(seen_seq, std::memory_order_release);
      } else {
        std::this_thread::sleep_for(std::chrono::milliseconds(5));
      }
    }
    return 2;
  });

  auto step_pull = [&]() -> bool {
    const int next = pull_seq.load() + 1;
    pull_seq.store(next, std::memory_order_release);
    return WaitFor([&] { return pull_done.load(std::memory_order_acquire) >= next; });
  };
  auto out_sample = [&]() -> float {
    std::lock_guard g(out_mu);
    return last_out[0];
  };

  FakeBridgeClient a, b;
  a.value.store(0.4f);
  b.value.store(0.5f);

  auto ma = registry.Attach("Cable-1", &a, 0);
  if (!ma || !WaitFor([&] { return flushes.load() == 1; })) return 20;
#ifdef _WIN32
  auto mb = registry.Attach("cable-1", &b, 0);
#else
  auto mb = registry.Attach("Cable-1", &b, 0);
#endif
  if (!mb || ma.get() != mb.get() || starts.load() != 1 || flushes.load() != 1) return 21;

  // Both muted: output is exact silence while both are still drained.
  if (!step_pull() || out_sample() != 0.0f || a.pulls.load() != 1 || b.pulls.load() != 1) return 22;

  // Unmuting a flushes the output. Quiet samples pass through unchanged.
  auto [ok1, req1] = ma->SetClientGate(&a, 3);
  if (!ok1 || !WaitFor([&] { return ma->AppliedRevision() >= req1; }) || flushes.load() != 2) return 23;
  if (!step_pull() || !Near(out_sample(), 0.4f)) return 24;

  // One active microphone still goes through the same soft knee as a mix.
  for (float peak : {-1.0f, 1.0f}) {
    a.value.store(peak);
    if (!step_pull() || !Near(out_sample(), SoftClip(peak)) || std::fabs(out_sample()) >= 1.0f) return 39;
  }

  // Unmute b while a is active: NO OS flush, output is SoftClip(0.6 + 0.5).
  a.value.store(0.6f);
  auto [ok2, req2] = mb->SetClientGate(&b, 3);
  if (!ok2 || req2 != req1 || flushes.load() != 2) return 25;
  if (!step_pull() || !Near(out_sample(), SoftClip(1.1f))) return 26;

  // Non-finite sample from one peer does not poison another active peer's audio.
  a.value.store(std::numeric_limits<float>::quiet_NaN());
  if (!step_pull() || !Near(out_sample(), 0.5f)) return 27;
  a.value.store(0.6f);

  // Mute a while b stays active: NO OS flush (no glitch to b), a still drained, output = b.
  const int a_pulls_before = a.pulls.load();
  auto [ok3, req3] = ma->SetClientGate(&a, 4);
  if (!ok3 || req3 != req1 || flushes.load() != 2) return 28;
  if (!step_pull() || !Near(out_sample(), 0.5f) || a.pulls.load() != a_pulls_before + 1) return 29;
  if (a.last_applied_gate.load() != 4) return 30;

  // Detach b (last unmuted peer) while a stays muted: triggers OS flush.
  registry.Detach(mb, &b);
  if (!WaitFor([&] { return flushes.load() == 3; })) return 31;
  if (!step_pull() || out_sample() != 0.0f) return 32;

  // Per-peer pull failure isolates only the failing client; a keeps streaming.
  FakeBridgeClient bad;
  bad.fail_pull.store(true);
  auto mbad = registry.Attach("Cable-1", &bad, 3);
  auto [ok4, req4] = ma->SetClientGate(&a, 5);
  if (!mbad || !ok4 || !WaitFor([&] { return ma->AppliedRevision() >= req4; })) return 33;
  if (!step_pull() || bad.errors.load() != 1 || a.errors.load() != 0 || !Near(out_sample(), 0.6f)) return 34;

  registry.Detach(mbad, &bad);
  registry.Detach(ma, &a);

  // Bridge runner failure notifies attached client and allows a fresh mixer before detach.
  FakeBridgeClient c, d;
  fail_next.store(true);
  auto mc = registry.Attach("Cable-1", &c, 0);
  if (!mc || !WaitFor([&] { return c.errors.load() == 1; })) return 35;
  {
    std::lock_guard g(c.err_mu);
    if (c.last_hr.load() != -12345 || c.last_op != "simulated cable loss") return 36;
  }
  auto md = registry.Attach("Cable-1", &d, 0);
  if (!md || md.get() == mc.get() ||
      !WaitFor([&] { return md->AppliedRevision() >= 1; }) || starts.load() != 3) {
    return 37;
  }
  registry.Detach(mc, &c);
  if (!step_pull() || d.pulls.load() != 1 || d.errors.load() != 0) return 38;
  registry.Detach(md, &d);
  return 0;
}

}  // namespace

int main() {
  if (int rc = TestSoftClip(); rc != 0) {
    std::printf("TestSoftClip failed: %d\n", rc);
    return 1;
  }
  if (int rc = TestEndpointIdentity(); rc != 0) {
    std::printf("TestEndpointIdentity failed: %d\n", rc);
    return 1;
  }
  if (int rc = TestCaptureContinuity(); rc != 0) {
    std::printf("TestCaptureContinuity failed: %d\n", rc);
    return 1;
  }
  if (int rc = TestResampledGap(); rc != 0) {
    std::printf("TestResampledGap failed: %d\n", rc);
    return 1;
  }
  if (int rc = TestCaptureBoundary(); rc != 0) {
    std::printf("TestCaptureBoundary failed: %d\n", rc);
    return 1;
  }
  if (int rc = TestCaptureHub(); rc != 0) {
    std::printf("TestCaptureHub failed: %d\n", rc);
    return 1;
  }
  if (int rc = TestBridgeMixer(); rc != 0) {
    std::printf("TestBridgeMixer failed: %d\n", rc);
    return 1;
  }
  std::puts("AudioHub soft-clip, CaptureHub fan-out, and BridgeMixer mixing/flush contracts passed");
  return 0;
}
