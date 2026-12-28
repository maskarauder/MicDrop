// SPDX-License-Identifier: MPL-2.0
#include "audio_device.h"
#include "api/make_ref_counted.h"

#include <array>
#include <atomic>
#include <chrono>
#include <cstdio>
#include <cstring>
#include <thread>

namespace {

using micdrop::AudioDevice;
using micdrop::BridgeRegistry;
using micdrop::CaptureRegistry;

template <typename Pred>
bool WaitFor(Pred&& pred, int timeout_ms = 3000) {
  const auto deadline = std::chrono::steady_clock::now() + std::chrono::milliseconds(timeout_ms);
  while (std::chrono::steady_clock::now() < deadline) {
    if (pred()) return true;
    std::this_thread::sleep_for(std::chrono::milliseconds(5));
  }
  return pred();
}

int TestDuplexMuteFlushSurvivesCaptureLoss() {
  std::atomic<bool> capture_started{false};
  std::atomic<bool> fail_capture{false};

  CaptureRegistry capture_registry([&](const char* /*endpoint*/, mdw_cancel* /*cancel*/,
                                       const std::atomic<bool>& cancelled, void* ctx,
                                       mdw_format_sink format, mdw_packet_sink /*packet*/,
                                       mdw_error* /*err*/) -> int {
    mdw_report rep{};
    std::snprintf(rep.device.id, sizeof(rep.device.id), "%s", "resolved-speaker");
    rep.sample_rate = 48000;
    rep.channels = 2;
    rep.channel_mask = 3;
    if (format(ctx, &rep) != 0) return 1;
    capture_started.store(true, std::memory_order_release);
    while (!cancelled.load(std::memory_order_acquire)) {
      if (fail_capture.load(std::memory_order_acquire)) return 1;
      std::this_thread::sleep_for(std::chrono::milliseconds(5));
    }
    return 2;
  });

  std::atomic<int> flushes{0};
  std::atomic<int> delay_flush_ms{0};

  BridgeRegistry bridge_registry([&](const char* /*endpoint*/, mdw_cancel* /*cancel*/,
                                     const std::atomic<bool>& cancelled, void* ctx,
                                     mdw_bridge_pull pull, mdw_bridge_gate gate,
                                     mdw_bridge_applied applied, mdw_bridge_status status,
                                     mdw_error* /*err*/) -> int {
    uint64_t rev = gate(ctx);
    std::array<float, 960> buf{};
    if (pull(ctx, buf.data(), 480) != 0) return 1;
    ++flushes;
    applied(ctx, rev);
    mdw_bridge_report rep{};
    rep.buffer_frames = 480;
    rep.mix_rate = 48000;
    rep.mix_channels = 2;
    status(ctx, &rep);

    while (!cancelled.load(std::memory_order_acquire)) {
      const uint64_t cur = gate(ctx);
      if (cur != rev) {
        const int delay = delay_flush_ms.load(std::memory_order_acquire);
        if (delay > 0) std::this_thread::sleep_for(std::chrono::milliseconds(delay));
        if (cancelled.load(std::memory_order_acquire)) return 2;
        rev = cur;
        if (pull(ctx, buf.data(), 480) != 0) return 1;
        ++flushes;
        applied(ctx, rev);
      } else {
        std::this_thread::sleep_for(std::chrono::milliseconds(5));
      }
    }
    return 2;
  });

  auto device = webrtc::make_ref_counted<AudioDevice>(
      5, "speaker-a", "cable-1", &capture_registry, &bridge_registry);
  if (device->Init() != 0 || device->StartRecording() != 0 || device->StartPlayout() != 0) return 1;
  device->Authorize();
  if (!WaitFor([&] { return capture_started.load(std::memory_order_acquire) && flushes.load() >= 1; })) {
    return 2;
  }

  // Unmute while both directions are healthy.
  if (!device->SetMicrophoneMuted(false) || device->MicrophoneMuted() ||
      device->CaptureFailed() || device->BridgeFailed()) {
    return 3;
  }

  // Drop desktop loopback capture while keeping the microphone return cable healthy.
  fail_capture.store(true, std::memory_order_release);
  if (!WaitFor([&] { return device->CaptureFailed(); })) return 4;
  if (device->BridgeFailed()) return 5;

  // Muting after capture loss must still wait for the cable queue flush and succeed.
  const int flushes_before_mute = flushes.load();
  delay_flush_ms.store(120, std::memory_order_release);
  const auto mute_start = std::chrono::steady_clock::now();
  if (!device->SetMicrophoneMuted(true)) return 6;
  const auto mute_elapsed_ms = std::chrono::duration_cast<std::chrono::milliseconds>(
      std::chrono::steady_clock::now() - mute_start).count();
  if (mute_elapsed_ms < 80) return 7;
  if (flushes.load() <= flushes_before_mute) return 8;
  if (!device->MicrophoneMuted() || !device->CaptureFailed() || device->BridgeFailed()) return 9;

  // Unmuting while capture is failed but the cable is healthy must also wait and succeed.
  const int flushes_before_unmute = flushes.load();
  delay_flush_ms.store(60, std::memory_order_release);
  if (!device->SetMicrophoneMuted(false)) return 10;
  if (flushes.load() <= flushes_before_unmute) return 11;
  if (device->MicrophoneMuted() || !device->CaptureFailed() || device->BridgeFailed()) return 12;

  device->Terminate();
  return 0;
}

int TestDuplexMissingMixerAfterCaptureLossRecordsBridgeError() {
  CaptureRegistry capture_registry([](const char* /*endpoint*/, mdw_cancel* /*cancel*/,
                                      const std::atomic<bool>& /*cancelled*/, void* /*ctx*/,
                                      mdw_format_sink /*format*/, mdw_packet_sink /*packet*/,
                                      mdw_error* /*err*/) -> int {
    return 1;
  });

  BridgeRegistry bridge_registry([](const char* /*endpoint*/, mdw_cancel* /*cancel*/,
                                    const std::atomic<bool>& cancelled, void* ctx,
                                    mdw_bridge_pull pull, mdw_bridge_gate gate,
                                    mdw_bridge_applied applied, mdw_bridge_status /*status*/,
                                    mdw_error* /*err*/) -> int {
    std::array<float, 960> buf{};
    if (pull(ctx, buf.data(), 480) != 0) return 1;
    applied(ctx, gate(ctx));
    while (!cancelled.load(std::memory_order_acquire)) {
      std::this_thread::sleep_for(std::chrono::milliseconds(5));
    }
    return 2;
  });

  auto device = webrtc::make_ref_counted<AudioDevice>(
      5, "speaker-a", "cable-1", &capture_registry, &bridge_registry);
  if (device->Init() != 0 || device->StartRecording() != 0) return 1;
  device->Authorize();
  if (!WaitFor([&] { return device->CaptureFailed(); })) return 2;
  if (device->BridgeFailed()) return 3;

  // Playout was never started (bridge_mixer_ is null). Capture failure must not
  // mask recording the bridge error when mute control fails.
  if (device->SetMicrophoneMuted(true)) return 4;
  if (!device->BridgeFailed()) return 5;
  const auto err = device->BridgeError();
  if (err.hresult != -2147023436 || std::strcmp(err.message, "Apply microphone cable mute state") != 0) {
    return 6;
  }

  device->Terminate();
  return 0;
}

int TestUnmuteFailsClosedOnBridgeFailure() {
  CaptureRegistry capture_registry([](const char* /*endpoint*/, mdw_cancel* /*cancel*/,
                                      const std::atomic<bool>& cancelled, void* ctx,
                                      mdw_format_sink format, mdw_packet_sink /*packet*/,
                                      mdw_error* /*err*/) -> int {
    mdw_report rep{};
    std::snprintf(rep.device.id, sizeof(rep.device.id), "%s", "resolved-speaker");
    rep.sample_rate = 48000;
    rep.channels = 2;
    rep.channel_mask = 3;
    if (format(ctx, &rep) != 0) return 1;
    while (!cancelled.load(std::memory_order_acquire)) {
      std::this_thread::sleep_for(std::chrono::milliseconds(5));
    }
    return 2;
  });

  std::atomic<bool> bridge_ready{false};
  std::atomic<int> gate_changes_seen{0};

  BridgeRegistry bridge_registry([&](const char* /*endpoint*/, mdw_cancel* /*cancel*/,
                                     const std::atomic<bool>& cancelled, void* ctx,
                                     mdw_bridge_pull pull, mdw_bridge_gate gate,
                                     mdw_bridge_applied applied, mdw_bridge_status /*status*/,
                                     mdw_error* err) -> int {
    uint64_t rev = gate(ctx);
    std::array<float, 960> buf{};
    if (pull(ctx, buf.data(), 480) != 0) return 1;
    applied(ctx, rev);
    bridge_ready.store(true, std::memory_order_release);

    while (!cancelled.load(std::memory_order_acquire)) {
      const uint64_t cur = gate(ctx);
      if (cur != rev) {
        ++gate_changes_seen;
        std::this_thread::sleep_for(std::chrono::milliseconds(40));
        err->hresult = -22222;
        std::snprintf(err->message, sizeof(err->message), "%s", "simulated cable loss mid-unmute");
        return 1;
      }
      std::this_thread::sleep_for(std::chrono::milliseconds(5));
    }
    return 2;
  });

  auto device = webrtc::make_ref_counted<AudioDevice>(
      5, "speaker-a", "cable-1", &capture_registry, &bridge_registry);
  if (device->Init() != 0 || device->StartRecording() != 0 || device->StartPlayout() != 0) return 1;
  device->Authorize();
  if (!WaitFor([&] { return bridge_ready.load(std::memory_order_acquire); })) return 2;

  // Unmuting when the cable fails mid-wait must return false, preserve the
  // bridge error, and fail closed with MicrophoneMuted() == true.
  if (device->SetMicrophoneMuted(false)) return 3;
  if (!device->BridgeFailed() || !device->MicrophoneMuted()) return 4;
  const auto err = device->BridgeError();
  if (err.hresult != -22222 || std::strcmp(err.message, "simulated cable loss mid-unmute") != 0) {
    return 5;
  }

  // Subsequent unmute attempts on an already-failed bridge must fail closed immediately.
  const int changes_before = gate_changes_seen.load();
  if (device->SetMicrophoneMuted(false)) return 6;
  if (!device->MicrophoneMuted() || gate_changes_seen.load() != changes_before) return 7;
  if (device->BridgeError().hresult != -22222) return 8;

  device->Terminate();
  return 0;
}

}  // namespace

int main() {
  if (int rc = TestDuplexMuteFlushSurvivesCaptureLoss(); rc != 0) {
    std::printf("TestDuplexMuteFlushSurvivesCaptureLoss failed: %d\n", rc);
    return 1;
  }
  if (int rc = TestDuplexMissingMixerAfterCaptureLossRecordsBridgeError(); rc != 0) {
    std::printf("TestDuplexMissingMixerAfterCaptureLossRecordsBridgeError failed: %d\n", rc);
    return 1;
  }
  if (int rc = TestUnmuteFailsClosedOnBridgeFailure(); rc != 0) {
    std::printf("TestUnmuteFailsClosedOnBridgeFailure failed: %d\n", rc);
    return 1;
  }
  std::puts("AudioDevice duplex mute flush and fail-closed bridge contracts passed");
  return 0;
}
