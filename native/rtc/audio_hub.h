// SPDX-License-Identifier: MPL-2.0
#ifndef MICDROP_RTC_AUDIO_HUB_H
#define MICDROP_RTC_AUDIO_HUB_H

#include "../platform/windows/bridge.h"
#include "../platform/windows/capture.h"
#include "../platform/windows/pcm.h"
#include "common_audio/resampler/include/push_resampler.h"
#include "stereo.h"

#include <algorithm>
#include <array>
#include <atomic>
#include <cctype>
#include <cmath>
#include <condition_variable>
#include <cstddef>
#include <cstdint>
#include <cstdio>
#include <cstring>
#include <functional>
#include <memory>
#include <mutex>
#include <string>
#include <thread>
#include <unordered_map>
#include <utility>

#ifndef _WIN32
#include <strings.h>
#endif

namespace micdrop {

inline constexpr int32_t kHubErrFail = -2147467259;         // E_FAIL
inline constexpr int32_t kHubErrOutOfMemory = -2147024882;  // E_OUTOFMEMORY

inline bool SameEndpointId(const char* a, const char* b) {
  if (!a || !b) return a == b;
#ifdef _WIN32
  while (*a && *b) {
    unsigned char ca = static_cast<unsigned char>(*a++);
    unsigned char cb = static_cast<unsigned char>(*b++);
    if (ca >= 'A' && ca <= 'Z') ca = static_cast<unsigned char>(ca - 'A' + 'a');
    if (cb >= 'A' && cb <= 'Z') cb = static_cast<unsigned char>(cb - 'A' + 'a');
    if (ca != cb) return false;
  }
  return *a == *b;
#else
  return std::strcmp(a, b) == 0;
#endif
}

inline std::string NormalizeEndpointKey(const std::string& id) {
#ifdef _WIN32
  std::string key;
  key.reserve(id.size());
  for (char ch : id) {
    unsigned char c = static_cast<unsigned char>(ch);
    if (c >= 'A' && c <= 'Z') c = static_cast<unsigned char>(c - 'A' + 'a');
    key.push_back(static_cast<char>(c));
  }
  return key;
#else
  return id;
#endif
}

// Unity gain through magnitude 0.85 (-1.4 dBFS), then a C1 tanh knee into
// [-1, 1] even for one active microphone. Non-finite samples become 0.
inline float SoftClip(float sample) {
  if (!std::isfinite(sample)) return 0.0f;
  constexpr float kKnee = 0.85f;
  constexpr float kHeadroom = 1.0f - kKnee;
  const float mag = std::fabs(sample);
  if (mag <= kKnee) return sample;
  const float shaped = kKnee + kHeadroom * std::tanh((mag - kKnee) / kHeadroom);
  return std::copysign(std::min(shaped, 1.0f), sample);
}

enum class HubAttachResult {
  kAttached,
  kRejected,
  kUnavailable,
};

struct CaptureClient {
  virtual ~CaptureClient() = default;
  // Return false to reject the resolved capture device (e.g. feedback loop).
  virtual bool OnCaptureFormat(const char* device_id, uint32_t sample_rate, uint32_t channels) = 0;
  virtual void OnCaptureSamples(const int16_t* samples) = 0;
  virtual void OnCaptureFailed() = 0;
};

using CaptureRunner = std::function<int(
    const char* endpoint_id, mdw_cancel* cancel, const std::atomic<bool>& cancelled, void* context,
    mdw_format_sink format, mdw_packet_sink packet, mdw_error* error)>;

inline int DefaultCaptureRunner(
    const char* endpoint_id, mdw_cancel* cancel, const std::atomic<bool>& /*cancelled*/,
    void* context, mdw_format_sink format, mdw_packet_sink packet, mdw_error* error) {
  return mdw_capture_live(endpoint_id, cancel, context, format, packet, error);
}

class CaptureRegistry;

// Ref-counted loopback capture shared across peers targeting the same endpoint.
// Lock order: AudioDevice::producer_mutex_ -> CaptureRegistry::mutex_ -> slots_mutex_.
// Threads are never joined while holding any registry or slot mutex.
class CaptureHub {
 public:
  static constexpr size_t kMaxClients = 16;

  CaptureHub(std::string endpoint, CaptureRunner runner, std::function<void()> on_exit)
      : endpoint_(std::move(endpoint)), runner_(std::move(runner)), on_exit_(std::move(on_exit)) {}

  ~CaptureHub() { StopAndJoin(); }

  HubAttachResult Attach(CaptureClient* client) {
    std::lock_guard lock(slots_mutex_);
    if (stopping_ || failed_) return HubAttachResult::kUnavailable;
    size_t free_index = kMaxClients;
    for (size_t i = 0; i < kMaxClients; ++i) {
      if (slots_[i].client == client) return HubAttachResult::kAttached;
      if (!slots_[i].client && free_index == kMaxClients) free_index = i;
    }
    if (free_index == kMaxClients) {
      client->OnCaptureFailed();
      return HubAttachResult::kRejected;
    }
    if (format_valid_ &&
        !client->OnCaptureFormat(resolved_device_id_.c_str(), source_rate_, source_channels_)) {
      client->OnCaptureFailed();
      return HubAttachResult::kRejected;
    }
    slots_[free_index] = Slot{client, false, packet_id_.load()};
    return HubAttachResult::kAttached;
  }

  // Keep the shared stream intact. Only this listener needs a fresh block.
  void ResumeAfterDeafen(CaptureClient* client) {
    std::lock_guard lock(slots_mutex_);
    for (auto& slot : slots_) {
      if (slot.client == client) {
        slot.after_packet = packet_id_.load();
        return;
      }
    }
  }

  bool Start() {
    cancel_ = mdw_cancel_create();
    if (!cancel_) {
      std::lock_guard lock(slots_mutex_);
      failed_ = true;
      stopping_ = true;
      return false;
    }
    try {
      thread_ = std::thread([this] { Run(); });
      return true;
    } catch (...) {
      mdw_cancel_free(cancel_);
      cancel_ = nullptr;
      std::lock_guard lock(slots_mutex_);
      failed_ = true;
      stopping_ = true;
      return false;
    }
  }

  // Returns true if this caller must call StopAndJoin() outside all mutexes.
  bool Detach(CaptureClient* client) {
    std::lock_guard lock(slots_mutex_);
    size_t active = 0;
    for (auto& slot : slots_) {
      if (slot.client == client) {
        slot = Slot{};
      } else if (slot.client && !slot.failed) {
        ++active;
      }
    }
    if (active == 0 && !stopping_) {
      stopping_ = true;
      return true;
    }
    return false;
  }

  void RequestCancel() {
    cancelled_.store(true, std::memory_order_release);
    std::lock_guard lock(cancel_mutex_);
    if (cancel_) mdw_cancel_request(cancel_);
  }

  void StopAndJoin() {
    RequestCancel();
    if (thread_.joinable()) thread_.join();
    mdw_cancel* c = nullptr;
    {
      std::lock_guard lock(cancel_mutex_);
      c = cancel_;
      cancel_ = nullptr;
    }
    mdw_cancel_free(c);
  }

  void State(bool& stopping, bool& failed) const {
    std::lock_guard lock(slots_mutex_);
    stopping = stopping_;
    failed = failed_;
  }

 private:
  friend class CaptureRegistry;

  struct Slot {
    CaptureClient* client = nullptr;
    bool failed = false;
    uint64_t after_packet = 0;
  };

  void Run() {
    int result = 1;
    try {
      mdw_error error{};
      result = runner_(endpoint_.c_str(), cancel_, cancelled_, this, &Format, &Packet, &error);
    } catch (...) {
      result = 1;
    }
    if (result != 2) {
      std::lock_guard lock(slots_mutex_);
      failed_ = true;
      for (auto& slot : slots_) {
        if (slot.client && !slot.failed) {
          slot.failed = true;
          slot.client->OnCaptureFailed();
        }
      }
    }
    if (on_exit_) on_exit_();
  }

  static int Format(void* context, const mdw_report* format) {
    auto& self = *static_cast<CaptureHub*>(context);
    if (!format || format->sample_rate % 100 != 0 ||
        !self.matrix_.Configure(format->channels, format->channel_mask)) {
      return 1;
    }
    const size_t in_frames = format->sample_rate / 100;
    if (in_frames == 0 || in_frames > self.input_.size() / 2) return 1;
    self.input_frames_ = in_frames;
    self.resampler_ = std::make_unique<webrtc::PushResampler<int16_t>>(in_frames, 480, 2);
    self.PrimeWithSilence();

    std::lock_guard lock(self.slots_mutex_);
    const size_t id_len = strnlen(format->device.id, sizeof(format->device.id));
    self.resolved_device_id_.assign(format->device.id, id_len);
    self.source_rate_ = format->sample_rate;
    self.source_channels_ = format->channels;
    self.format_valid_ = true;
    size_t active = 0;
    for (auto& slot : self.slots_) {
      if (!slot.client || slot.failed) continue;
      if (!slot.client->OnCaptureFormat(
              self.resolved_device_id_.c_str(), self.source_rate_, self.source_channels_)) {
        slot.failed = true;
        slot.client->OnCaptureFailed();
      } else {
        ++active;
      }
    }
    if (active == 0) {
      self.failed_ = true;
      return 1;
    }
    return 0;
  }

  void ResampleBlock() {
    resampler_->Resample(
        webrtc::InterleavedView<const int16_t>(input_.data(), input_frames_, 2),
        webrtc::InterleavedView<int16_t>(output_.data(), 480, 2));
  }

  // One silent 10 ms block replaces the resampler's short filter history.
  // Discard the output. Never allocate or send an extra packet on a gap.
  void PrimeWithSilence() {
    filled_ = 0;
    input_.fill(0);
    ResampleBlock();
    history_packet_ = 0;
  }

  static int Packet(void* context, const float* samples, uint32_t frames, uint32_t flags) {
    auto& self = *static_cast<CaptureHub*>(context);
    // Publish the boundary before even priming the filter on a discontinuity.
    // A listener joining mid-callback must wait for the next input packet.
    const uint64_t packet = ++self.packet_id_;
    const uint32_t channels = self.source_channels_;
    if (channels == 0 || !self.resampler_ || (frames > 0 && !samples)) return 1;
    if ((flags & 1) != 0) {  // AUDCLNT_BUFFERFLAGS_DATA_DISCONTINUITY
      self.filled_ = 0;
      if (self.history_packet_) self.PrimeWithSilence();
    }
    for (uint32_t frame = 0; frame < frames; ++frame) {
      if (!self.filled_) self.first_packet_ = packet;
      const auto mixed = self.matrix_.Mix(samples + static_cast<size_t>(frame) * channels);
      self.input_[self.filled_ * 2] = pcm::to_pcm16(mixed[0]);
      self.input_[self.filled_ * 2 + 1] = pcm::to_pcm16(mixed[1]);
      if (++self.filled_ == self.input_frames_) {
        self.ResampleBlock();
        // Non-48 kHz filters can still contain part of the preceding 10 ms.
        const auto oldest = self.history_packet_ ? self.history_packet_ : self.first_packet_;
        self.history_packet_ = self.input_frames_ != 480 ? self.first_packet_ : 0;
        {
          std::lock_guard lock(self.slots_mutex_);
          static constexpr std::array<int16_t, 960> silence{};
          for (const auto& slot : self.slots_) {
            if (slot.client && !slot.failed) {
              const auto& block = oldest > slot.after_packet ? self.output_ : silence;
              slot.client->OnCaptureSamples(block.data());
            }
          }
        }
        self.filled_ = 0;
      }
    }
    return 0;
  }

  const std::string endpoint_;
  CaptureRunner runner_;
  std::function<void()> on_exit_;
  mutable std::mutex slots_mutex_;
  std::array<Slot, kMaxClients> slots_{};
  bool format_valid_ = false;
  std::string resolved_device_id_;
  uint32_t source_rate_ = 0;
  uint32_t source_channels_ = 0;
  bool stopping_ = false;
  bool failed_ = false;
  bool exited_ = false;  // Guarded by CaptureRegistry::mutex_.

  std::atomic<bool> cancelled_{false};
  std::mutex cancel_mutex_;
  mdw_cancel* cancel_ = nullptr;
  std::thread thread_;

  StereoMatrix matrix_;
  std::unique_ptr<webrtc::PushResampler<int16_t>> resampler_;
  std::array<int16_t, 7680> input_{};  // <= 384 kHz, stereo, 10 ms
  std::array<int16_t, 960> output_{};
  size_t filled_ = 0;
  size_t input_frames_ = 0;
  std::atomic<uint64_t> packet_id_{0};  // Last input callback started, visible to control threads.
  uint64_t first_packet_ = 0;           // Capture thread only, first input in this block.
  uint64_t history_packet_ = 0;         // First input in the filter history, zero on passthrough.
};

class CaptureRegistry {
 public:
  explicit CaptureRegistry(CaptureRunner runner = DefaultCaptureRunner) : runner_(std::move(runner)) {}

  static CaptureRegistry& Default() {
    static auto* instance = new CaptureRegistry();
    return *instance;
  }

  std::shared_ptr<CaptureHub> Attach(const std::string& endpoint, CaptureClient* client) {
    const std::string key = NormalizeEndpointKey(endpoint);
    std::unique_lock lock(mutex_);
    for (;;) {
      auto it = hubs_.find(key);
      if (it != hubs_.end()) {
        auto hub = it->second;
        const auto res = hub->Attach(client);
        if (res == HubAttachResult::kAttached) return hub;
        if (res == HubAttachResult::kRejected) return nullptr;
        bool stopping = false;
        bool failed = false;
        hub->State(stopping, failed);
        if (stopping) {
          cv_.wait(lock, [&] {
            auto cur = hubs_.find(key);
            return cur == hubs_.end() || cur->second != hub;
          });
          continue;
        }
        if (failed) {
          cv_.wait(lock, [&] { return hub->exited_; });
          auto cur = hubs_.find(key);
          if (cur != hubs_.end() && cur->second == hub) hubs_.erase(cur);
          continue;
        }
        continue;
      }

      auto hub = std::make_shared<CaptureHub>(endpoint, runner_, std::function<void()>{});
      hub->on_exit_ = [this, raw = hub.get()] {
        {
          std::lock_guard g(mutex_);
          raw->exited_ = true;
        }
        cv_.notify_all();
      };
      if (hub->Attach(client) != HubAttachResult::kAttached) return nullptr;
      if (!hub->Start()) {
        client->OnCaptureFailed();
        return nullptr;
      }
      hubs_.emplace(key, hub);
      return hub;
    }
  }

  void Detach(const std::shared_ptr<CaptureHub>& hub, CaptureClient* client) {
    if (!hub) return;
    bool need_stop = false;
    {
      std::lock_guard lock(mutex_);
      need_stop = hub->Detach(client);
    }
    if (!need_stop) return;
    hub->StopAndJoin();
    {
      std::lock_guard lock(mutex_);
      const std::string key = NormalizeEndpointKey(hub->endpoint_);
      auto it = hubs_.find(key);
      if (it != hubs_.end() && it->second == hub) hubs_.erase(it);
    }
    cv_.notify_all();
  }

 private:
  CaptureRunner runner_;
  std::mutex mutex_;
  std::condition_variable cv_;
  std::unordered_map<std::string, std::shared_ptr<CaptureHub>> hubs_;
};

struct BridgeClient {
  virtual ~BridgeClient() = default;
  // Writes exactly frames*2 stereo float32 samples for `gate` (zeros when muted).
  // Return false only if this client's transport failed; other peers keep running.
  virtual bool PullBridge(float* stereo, uint32_t frames, uint64_t gate) = 0;
  virtual void OnBridgeStatus(const mdw_bridge_report* report) = 0;
  virtual void OnBridgeApplied(uint64_t pulled_gate, uint64_t mixer_revision) = 0;
  virtual void OnBridgeError(int32_t hresult, const char* operation) = 0;
};

using BridgeRunner = std::function<int(
    const char* render_endpoint_id, mdw_cancel* cancel, const std::atomic<bool>& cancelled,
    void* context, mdw_bridge_pull pull, mdw_bridge_gate gate, mdw_bridge_applied applied,
    mdw_bridge_status status, mdw_error* error)>;

inline int DefaultBridgeRunner(
    const char* render_endpoint_id, mdw_cancel* cancel, const std::atomic<bool>& /*cancelled*/,
    void* context, mdw_bridge_pull pull, mdw_bridge_gate gate, mdw_bridge_applied applied,
    mdw_bridge_status status, mdw_error* error) {
  return mdw_bridge_live(render_endpoint_id, cancel, context, pull, gate, applied, status, error);
}

class BridgeRegistry;

// Ref-counted pull-driven render bridge mixer shared across peers targeting the
// same explicit output cable. Pulls each peer's PlayoutBuffer into a single
// preallocated scratch buffer (no allocation in Pull), sums enabled peers in
// float32, and applies SoftClip. Triggers an OS-level Stop/Reset/Start flush
// only when the aggregate any-enabled bit flips (avoiding glitches to other
// active speakers while still flushing on single-phone or last-speaker mute).
// Lock order: AudioDevice::playout_mutex_ -> BridgeRegistry::mutex_ -> slots_mutex_.
class BridgeMixer {
 public:
  static constexpr size_t kMaxClients = 16;
  static constexpr uint32_t kMaxFrames = 4800;

  BridgeMixer(std::string endpoint, BridgeRunner runner, std::function<void()> on_exit)
      : endpoint_(std::move(endpoint)), runner_(std::move(runner)), on_exit_(std::move(on_exit)) {}

  ~BridgeMixer() { StopAndJoin(); }

  HubAttachResult Attach(BridgeClient* client, uint64_t initial_gate, bool started) {
    std::lock_guard lock(slots_mutex_);
    if (stopping_ || failed_) return HubAttachResult::kUnavailable;
    size_t free_index = kMaxClients;
    for (size_t i = 0; i < kMaxClients; ++i) {
      if (slots_[i].client == client) return HubAttachResult::kAttached;
      if (!slots_[i].client && free_index == kMaxClients) free_index = i;
    }
    if (free_index == kMaxClients) {
      client->OnBridgeError(kHubErrFail, "Too many concurrent microphone streams");
      return HubAttachResult::kRejected;
    }
    slots_[free_index] = Slot{client, initial_gate, UINT64_MAX, false};
    if (started) {
      UpdateMixerGateLocked();
    } else {
      const bool any = AnyEnabledLocked();
      mixer_gate_.store((uint64_t{1} << 1) | (any ? 1u : 0u), std::memory_order_release);
    }
    return HubAttachResult::kAttached;
  }

  bool Start() {
    cancel_ = mdw_cancel_create();
    if (!cancel_) {
      std::lock_guard lock(slots_mutex_);
      failed_ = true;
      stopping_ = true;
      return false;
    }
    try {
      thread_ = std::thread([this] { Run(); });
      return true;
    } catch (...) {
      mdw_cancel_free(cancel_);
      cancel_ = nullptr;
      std::lock_guard lock(slots_mutex_);
      failed_ = true;
      stopping_ = true;
      return false;
    }
  }

  // Updates one client's gate and returns {ok, required_mixer_revision}.
  std::pair<bool, uint64_t> SetClientGate(BridgeClient* client, uint64_t desired_gate) {
    std::lock_guard lock(slots_mutex_);
    if (failed_ || stopping_) return {false, 0};
    for (auto& slot : slots_) {
      if (slot.client == client) {
        if (slot.failed) return {false, 0};
        slot.desired_gate = desired_gate;
        const uint64_t rev = UpdateMixerGateLocked();
        return {true, rev};
      }
    }
    return {false, 0};
  }

  uint64_t AppliedRevision() const { return applied_mixer_rev_.load(std::memory_order_acquire); }

  // Returns true if this caller must call StopAndJoin() outside all mutexes.
  bool Detach(BridgeClient* client) {
    std::lock_guard lock(slots_mutex_);
    size_t active = 0;
    for (auto& slot : slots_) {
      if (slot.client == client) {
        slot = Slot{};
      } else if (slot.client && !slot.failed) {
        ++active;
      }
    }
    if (active == 0) {
      if (!stopping_) {
        stopping_ = true;
        return true;
      }
      return false;
    }
    // If the last unmuted phone detached while muted peers remain, flush the OS queue.
    UpdateMixerGateLocked();
    return false;
  }

  void RequestCancel() {
    cancelled_.store(true, std::memory_order_release);
    std::lock_guard lock(cancel_mutex_);
    if (cancel_) mdw_cancel_request(cancel_);
  }

  void StopAndJoin() {
    RequestCancel();
    if (thread_.joinable()) thread_.join();
    mdw_cancel* c = nullptr;
    {
      std::lock_guard lock(cancel_mutex_);
      c = cancel_;
      cancel_ = nullptr;
    }
    mdw_cancel_free(c);
  }

  void State(bool& stopping, bool& failed) const {
    std::lock_guard lock(slots_mutex_);
    stopping = stopping_;
    failed = failed_;
  }

 private:
  friend class BridgeRegistry;

  struct Slot {
    BridgeClient* client = nullptr;
    uint64_t desired_gate = 0;
    uint64_t pulled_gate = UINT64_MAX;
    bool failed = false;
  };

  bool AnyEnabledLocked() const {
    for (const auto& slot : slots_) {
      if (slot.client && !slot.failed && (slot.desired_gate & 1) != 0) return true;
    }
    return false;
  }

  uint64_t UpdateMixerGateLocked() {
    const bool any = AnyEnabledLocked();
    const uint64_t cur = mixer_gate_.load(std::memory_order_relaxed);
    uint64_t rev = cur >> 1;
    if (((cur & 1) != 0) != any) {
      ++rev;
      mixer_gate_.store((rev << 1) | (any ? 1u : 0u), std::memory_order_release);
    }
    return rev;
  }

  void Run() {
    mdw_error error{};
    int result = 1;
    try {
      result = runner_(endpoint_.c_str(), cancel_, cancelled_, this, &Pull, &Gate, &Applied, &Status, &error);
    } catch (...) {
      error.hresult = kHubErrFail;
      std::snprintf(error.message, sizeof(error.message), "%s", "Unexpected microphone bridge failure");
      result = 1;
    }
    if (result != 2) {
      const int32_t hr = error.hresult ? error.hresult : kHubErrFail;
      const char* op = error.message[0] ? error.message : "Microphone bridge failed";
      std::lock_guard lock(slots_mutex_);
      failed_ = true;
      for (auto& slot : slots_) {
        if (slot.client && !slot.failed) {
          slot.failed = true;
          slot.client->OnBridgeError(hr, op);
        }
      }
    }
    if (on_exit_) on_exit_();
  }

  static int Pull(void* context, float* stereo, uint32_t frames) {
    auto& self = *static_cast<BridgeMixer*>(context);
    if (!stereo || frames == 0 || frames > kMaxFrames) return 1;
    const size_t sample_count = static_cast<size_t>(frames) * 2;
    std::fill_n(stereo, sample_count, 0.0f);

    bool any_summed = false;
    bool slot_failed = false;
    {
      std::lock_guard lock(self.slots_mutex_);
      const uint64_t applied_rev = self.applied_mixer_rev_.load(std::memory_order_acquire);
      for (auto& slot : self.slots_) {
        if (!slot.client || slot.failed) continue;
        const uint64_t g = slot.desired_gate;
        if (!slot.client->PullBridge(self.scratch_.data(), frames, g)) {
          slot.failed = true;
          slot_failed = true;
          slot.client->OnBridgeError(kHubErrFail, "Pull decoded microphone audio");
          continue;
        }
        if ((g & 1) != 0) {
          any_summed = true;
          for (size_t i = 0; i < sample_count; ++i) {
            const float s = self.scratch_[i];
            if (std::isfinite(s)) stereo[i] += s;
          }
        }
        if (slot.pulled_gate != g) {
          slot.pulled_gate = g;
          slot.client->OnBridgeApplied(g, applied_rev);
        }
      }
      if (slot_failed) self.UpdateMixerGateLocked();
    }
    if (any_summed) {
      for (size_t i = 0; i < sample_count; ++i) {
        stereo[i] = SoftClip(stereo[i]);
      }
    }
    return 0;
  }

  static uint64_t Gate(void* context) {
    return static_cast<BridgeMixer*>(context)->mixer_gate_.load(std::memory_order_acquire);
  }

  static void Applied(void* context, uint64_t gate) {
    auto& self = *static_cast<BridgeMixer*>(context);
    const uint64_t rev = gate >> 1;
    self.applied_mixer_rev_.store(rev, std::memory_order_release);
    std::lock_guard lock(self.slots_mutex_);
    for (const auto& slot : self.slots_) {
      if (slot.client && !slot.failed) {
        slot.client->OnBridgeApplied(slot.pulled_gate, rev);
      }
    }
  }

  static void Status(void* context, const mdw_bridge_report* report) {
    auto& self = *static_cast<BridgeMixer*>(context);
    std::lock_guard lock(self.slots_mutex_);
    for (const auto& slot : self.slots_) {
      if (slot.client && !slot.failed) slot.client->OnBridgeStatus(report);
    }
  }

  const std::string endpoint_;
  BridgeRunner runner_;
  std::function<void()> on_exit_;
  mutable std::mutex slots_mutex_;
  std::array<Slot, kMaxClients> slots_{};
  // Initial revision 1 (disabled) so applied_mixer_rev_ (0) stays strictly behind
  // until mdw_bridge_live reports the initial Applied callback.
  std::atomic<uint64_t> mixer_gate_{uint64_t{1} << 1};
  std::atomic<uint64_t> applied_mixer_rev_{0};
  std::array<float, kMaxFrames * 2> scratch_{};
  bool stopping_ = false;
  bool failed_ = false;
  bool exited_ = false;  // Guarded by BridgeRegistry::mutex_.

  std::atomic<bool> cancelled_{false};
  std::mutex cancel_mutex_;
  mdw_cancel* cancel_ = nullptr;
  std::thread thread_;
};

class BridgeRegistry {
 public:
  explicit BridgeRegistry(BridgeRunner runner = DefaultBridgeRunner) : runner_(std::move(runner)) {}

  static BridgeRegistry& Default() {
    static auto* instance = new BridgeRegistry();
    return *instance;
  }

  std::shared_ptr<BridgeMixer> Attach(
      const std::string& endpoint, BridgeClient* client, uint64_t initial_gate) {
    const std::string key = NormalizeEndpointKey(endpoint);
    std::unique_lock lock(mutex_);
    for (;;) {
      auto it = mixers_.find(key);
      if (it != mixers_.end()) {
        auto mixer = it->second;
        const auto res = mixer->Attach(client, initial_gate, /*started=*/true);
        if (res == HubAttachResult::kAttached) return mixer;
        if (res == HubAttachResult::kRejected) return nullptr;
        bool stopping = false;
        bool failed = false;
        mixer->State(stopping, failed);
        if (stopping) {
          cv_.wait(lock, [&] {
            auto cur = mixers_.find(key);
            return cur == mixers_.end() || cur->second != mixer;
          });
          continue;
        }
        if (failed) {
          cv_.wait(lock, [&] { return mixer->exited_; });
          auto cur = mixers_.find(key);
          if (cur != mixers_.end() && cur->second == mixer) mixers_.erase(cur);
          continue;
        }
        continue;
      }

      auto mixer = std::make_shared<BridgeMixer>(endpoint, runner_, std::function<void()>{});
      mixer->on_exit_ = [this, raw = mixer.get()] {
        {
          std::lock_guard g(mutex_);
          raw->exited_ = true;
        }
        cv_.notify_all();
      };
      if (mixer->Attach(client, initial_gate, /*started=*/false) != HubAttachResult::kAttached) {
        return nullptr;
      }
      if (!mixer->Start()) {
        client->OnBridgeError(kHubErrOutOfMemory, "Start microphone playout thread");
        return nullptr;
      }
      mixers_.emplace(key, mixer);
      return mixer;
    }
  }

  void Detach(const std::shared_ptr<BridgeMixer>& mixer, BridgeClient* client) {
    if (!mixer) return;
    bool need_stop = false;
    {
      std::lock_guard lock(mutex_);
      need_stop = mixer->Detach(client);
    }
    if (!need_stop) return;
    mixer->StopAndJoin();
    {
      std::lock_guard lock(mutex_);
      const std::string key = NormalizeEndpointKey(mixer->endpoint_);
      auto it = mixers_.find(key);
      if (it != mixers_.end() && it->second == mixer) mixers_.erase(it);
    }
    cv_.notify_all();
  }

 private:
  BridgeRunner runner_;
  std::mutex mutex_;
  std::condition_variable cv_;
  std::unordered_map<std::string, std::shared_ptr<BridgeMixer>> mixers_;
};

}  // namespace micdrop

#endif
