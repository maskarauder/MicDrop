#include "audio_device.h"
#include "playout_transport.h"
#include "../platform/windows/pcm.h"
#include <chrono>
#include <cmath>
#include <cstdio>
#include <cstring>
#include <numbers>

namespace micdrop {
AudioDevice::AudioDevice(int source, std::string endpoint, std::string return_endpoint,
                         CaptureRegistry* capture_registry, BridgeRegistry* bridge_registry)
    : source_(source), endpoint_(std::move(endpoint)),
      return_endpoint_(source == 3 ? endpoint_ : std::move(return_endpoint)),
      capture_registry_(capture_registry ? capture_registry : &CaptureRegistry::Default()),
      bridge_registry_(bridge_registry ? bridge_registry : &BridgeRegistry::Default()),
      return_gate_(source == 2 ? 1 : 0) {}
AudioDevice::~AudioDevice() { Terminate(); }
int32_t AudioDevice::PlayoutDeviceName(uint16_t index, char* name, char* guid) {
  if (index != 0 || !name) return -1;
  const char* label = CableOutput(source_) ? "MicDrop explicit microphone cable" : "MicDrop decoded-PCM test sink";
  std::memcpy(name, label, std::strlen(label) + 1); if (guid) guid[0] = '\0'; return 0;
}
int32_t AudioDevice::RecordingDeviceName(uint16_t index, char* name, char* guid) {
  if (index != 0 || !name) return -1;
  constexpr char label[] = "MicDrop external desktop PCM";
  std::memcpy(name, label, sizeof(label)); if (guid) guid[0] = '\0'; return 0;
}
void AudioDevice::Authorize() { authorized_.store(true, std::memory_order_release); MaybeStart(); MaybeStartPlayout(); }
int32_t AudioDevice::StartRecording() {
  recording_.store(true, std::memory_order_release);
  try { MaybeStart(); return 0; }
  catch (...) { recording_.store(false, std::memory_order_release); failed_.store(true, std::memory_order_release); return -1; }
}
void AudioDevice::MaybeStart() {
  std::lock_guard lock(producer_mutex_);
  if (!authorized_.load(std::memory_order_acquire) || !recording_.load(std::memory_order_acquire) || !DesktopSource(source_)) return;
  if (LoopbackCapture(source_)) {
    if (capture_hub_ || failed_.load(std::memory_order_acquire)) return;
    capture_hub_ = capture_registry_->Attach(endpoint_, this);
    return;
  }
  if (producer_.joinable()) return;
  producer_ = std::thread([this] { Produce(); });
}
int32_t AudioDevice::StopRecording() {
  std::lock_guard lock(producer_mutex_);
  recording_.store(false, std::memory_order_release);
  if (capture_hub_) {
    auto hub = std::move(capture_hub_);
    capture_registry_->Detach(hub, this);
  }
  if (producer_.joinable()) producer_.join();
  return 0;
}
void AudioDevice::SetDesktopMuted(bool muted) {
  std::lock_guard lock(producer_mutex_);
  if (!muted && DesktopMuted() && capture_hub_) capture_hub_->ResumeAfterDeafen(this);
  desktop_muted_.store(muted, std::memory_order_release);
}
void AudioDevice::Send(const int16_t* samples) {
  auto* transport = transport_.load(std::memory_order_acquire);
  if (!recording_.load(std::memory_order_acquire) || !authorized_.load(std::memory_order_acquire) || !transport) return;
  SendStereo10ms(transport, samples, DesktopMuted());
  sent_frames_ += 480;
}
bool AudioDevice::OnCaptureFormat(const char* device_id, uint32_t sample_rate, uint32_t channels) {
  // Reject the return cable as the resolved default capture too. Otherwise the
  // cable can feed its own microphone signal back through desktop playback.
  if (!return_endpoint_.empty() && SameEndpointId(device_id, return_endpoint_.c_str())) return false;
  source_rate_.store(sample_rate, std::memory_order_release);
  source_channels_.store(channels, std::memory_order_release);
  return true;
}
void AudioDevice::OnCaptureSamples(const int16_t* samples) { Send(samples); }
void AudioDevice::OnCaptureFailed() { failed_.store(true, std::memory_order_release); }
void AudioDevice::Produce() {
  try {
    source_rate_.store(48000, std::memory_order_release);
    source_channels_.store(2, std::memory_order_release);
    std::array<int16_t, 960> samples{};
    uint64_t frame = 0;
    auto next = std::chrono::steady_clock::now();
    while (recording_.load(std::memory_order_acquire)) {
      for (size_t i = 0; i < 480; ++i, ++frame) {
        samples[i * 2] = pcm::to_pcm16(0.05f * static_cast<float>(std::sin(2 * std::numbers::pi * 440 * double(frame) / 48000)));
        samples[i * 2 + 1] = pcm::to_pcm16(0.05f * static_cast<float>(std::sin(2 * std::numbers::pi * 660 * double(frame) / 48000)));
      }
      Send(samples.data());
      next += std::chrono::milliseconds(10);
      if (next < std::chrono::steady_clock::now()) next = std::chrono::steady_clock::now();
      std::this_thread::sleep_until(next);
    }
  } catch (...) { failed_.store(true, std::memory_order_release); }
}
int32_t AudioDevice::StartPlayout() {
  if (CableOutput(source_)) {
    std::lock_guard lock(playout_mutex_);
    if (playing_.exchange(true)) return 0;
    try {
      if (authorized_.load(std::memory_order_acquire) && !bridge_mixer_ &&
          !bridge_failed_.load(std::memory_order_acquire)) {
        bridge_mixer_ = bridge_registry_->Attach(
            return_endpoint_, this, return_gate_.load(std::memory_order_acquire));
        return_applied_.notify_all();
      }
      return 0;
    } catch (...) {
      playing_.store(false, std::memory_order_release);
      FailBridge(kHubErrFail, "Start microphone playout thread");
      return -1;
    }
  }
  std::lock_guard lock(playout_mutex_);
  if (playing_.exchange(true) || playout_.joinable()) return 0;
  try { playout_ = std::thread([this] {
    std::array<float, 960> samples{};
    auto next = std::chrono::steady_clock::now();
    while (playing_.load(std::memory_order_acquire)) {
      // Exercise the live bridge's exact bounded adapter in headless loopback.
      const auto gate = return_gate_.load(std::memory_order_acquire);
      if (!PullBridge(samples.data(), 480, gate)) { failed_.store(true, std::memory_order_release); break; }
      // A control change during Pull must be applied by the next iteration.
      if (MicrophoneReturn(source_) && return_gate_.load(std::memory_order_acquire) == gate) OnBridgeApplied(gate, 0);
      next += std::chrono::milliseconds(10);
      if (next < std::chrono::steady_clock::now()) next = std::chrono::steady_clock::now();
      std::this_thread::sleep_until(next);
    }
  }); } catch (...) { playing_.store(false, std::memory_order_release); failed_.store(true, std::memory_order_release); return -1; }
  return 0;
}
int32_t AudioDevice::StopPlayout() {
  std::lock_guard lock(playout_mutex_);
  playing_.store(false, std::memory_order_release);
  return_applied_.notify_all();
  if (bridge_mixer_) {
    auto mixer = std::move(bridge_mixer_);
    bridge_registry_->Detach(mixer, this);
  }
  if (playout_.joinable()) playout_.join();
  // No mixer or headless thread can pull from this device after detach/join.
  // Keep the user's mute choice, but discard the old samples and acknowledgement.
  playout_buffer_.Reset();
  applied_gate_.store(UINT64_MAX, std::memory_order_release);
  return 0;
}

void AudioDevice::MaybeStartPlayout() {
  std::lock_guard lock(playout_mutex_);
  if (!CableOutput(source_) || !authorized_.load(std::memory_order_acquire) ||
      !playing_.load(std::memory_order_acquire) || bridge_mixer_ || bridge_failed_.load(std::memory_order_acquire)) {
    return;
  }
  bridge_mixer_ = bridge_registry_->Attach(return_endpoint_, this, return_gate_.load(std::memory_order_acquire));
  return_applied_.notify_all();
}
bool AudioDevice::SetMicrophoneMuted(bool muted) {
  if (!MicrophoneReturn(source_) || !authorized_.load(std::memory_order_acquire)) return false;
  const auto playout_failed = [&] {
    return CableOutput(source_) ? bridge_failed_.load(std::memory_order_acquire) : Failed();
  };
  const auto previous = return_gate_.load(std::memory_order_acquire);
  const bool enabled = !muted;
  if (enabled && playout_failed()) return false;
  uint64_t desired = previous;
  if (((previous & 1) != 0) != enabled) {
    desired = (((previous >> 1) + 1) << 1) | (enabled ? 1 : 0);
  }
  std::shared_ptr<BridgeMixer> mixer;
  uint64_t required_mixer_rev = 0;
  if (CableOutput(source_)) {
    const auto mixer_deadline = std::chrono::steady_clock::now() + std::chrono::seconds(5);
    bool gate_applied = false;
    bool set_gate_failed = false;
    for (;;) {
      {
        std::lock_guard lock(playout_mutex_);
        mixer = bridge_mixer_;
        if (mixer) {
          const auto [ok, rev] = mixer->SetClientGate(this, desired);
          if (!ok) {
            set_gate_failed = true;
            break;
          }
          required_mixer_rev = rev;
          if (desired != previous) {
            return_gate_.store(desired, std::memory_order_release);
          }
          gate_applied = true;
          break;
        }
        if (playout_failed()) return false;
        // Hold the same lock used by attachment so the first pull is muted.
        // Only a stopped output has no mixer acknowledgment to await.
        if (muted) {
          if (desired != previous) {
            return_gate_.store(desired, std::memory_order_release);
          }
          if (!playing_.load(std::memory_order_acquire)) return true;
        }
      }
      if (std::chrono::steady_clock::now() >= mixer_deadline) break;
      std::unique_lock lock(return_wait_mutex_);
      return_applied_.wait_for(lock, std::chrono::milliseconds(20));
    }
    if (set_gate_failed || !gate_applied) {
      if (!playout_failed()) FailBridge(-2147023436, "Apply microphone cable mute state");
      return false;
    }
  } else if (desired != previous) {
    return_gate_.store(desired, std::memory_order_release);
  }
  auto ready = [&] {
    if (applied_gate_.load(std::memory_order_acquire) != desired) return false;
    return !mixer || mixer->AppliedRevision() >= required_mixer_rev;
  };
  {
    std::unique_lock lock(return_wait_mutex_);
    const auto deadline = std::chrono::steady_clock::now() + std::chrono::seconds(5);
    // The render callback publishes atomics and never takes this control mutex.
    // Short waits also cover a notification racing with entry into wait().
    while (!ready() && !playout_failed() && playing_.load(std::memory_order_acquire) &&
           std::chrono::steady_clock::now() < deadline) {
      return_applied_.wait_for(lock, std::chrono::milliseconds(20));
    }
  }
  if (!playout_failed() && muted) {
    std::lock_guard lock(playout_mutex_);
    if (!playing_.load(std::memory_order_acquire) && !bridge_mixer_) {
      // Playout stopped while mute was waiting for the cable flush. Keep the
      // closed gate; a later StartPlayout must not reopen the previous unmute.
      if (!MicrophoneMuted()) {
        const uint64_t closed = ((return_gate_.load(std::memory_order_acquire) >> 1) + 1) << 1;
        return_gate_.store(closed, std::memory_order_release);
      }
      return true;
    }
  }
  if (!playout_failed() && (!playing_.load(std::memory_order_acquire) || !ready())) {
    FailBridge(-2147023436, "Apply microphone cable mute state");
  }
  const bool applied = !playout_failed() && playing_.load(std::memory_order_acquire) && ready();
  if (!applied && enabled && desired != previous) {
    // Fail closed if unmute did not apply (for example, bridge loss or timeout mid-wait).
    std::lock_guard lock(playout_mutex_);
    const uint64_t closed = ((desired >> 1) + 1) << 1;
    if (bridge_mixer_) {
      bridge_mixer_->SetClientGate(this, closed);
    } else if (mixer) {
      mixer->SetClientGate(this, closed);
    }
    return_gate_.store(closed, std::memory_order_release);
  }
  return applied;
}
void AudioDevice::FailBridge(int32_t hresult, const char* operation) {
  {
    std::lock_guard lock(return_error_mutex_);
    // Preserve the original render error if a control timeout races with it.
    if (!bridge_failed_.load(std::memory_order_acquire)) {
      return_error_.hresult = hresult;
      std::snprintf(return_error_.message, sizeof(return_error_.message), "%s", operation);
      bridge_failed_.store(true, std::memory_order_release);
    }
  }
  return_applied_.notify_all();
}
mdw_error AudioDevice::BridgeError() const {
  std::lock_guard lock(return_error_mutex_);
  return return_error_;
}
void AudioDevice::OnBridgeApplied(uint64_t pulled_gate, uint64_t /*mixer_revision*/) {
  if (pulled_gate != UINT64_MAX) applied_gate_.store(pulled_gate, std::memory_order_release);
  return_applied_.notify_all();
}
void AudioDevice::OnBridgeStatus(const mdw_bridge_report* report) {
  bridge_frames_ = report->frames_written;
  bridge_buffer_ = report->buffer_frames;
  bridge_mix_rate_ = report->mix_rate;
  bridge_mix_channels_ = report->mix_channels;
}
void AudioDevice::OnBridgeError(int32_t hresult, const char* operation) {
  FailBridge(hresult, operation);
}
bool AudioDevice::PullBridge(float* stereo, uint32_t frames, uint64_t gate) {
  const bool filled = playout_buffer_.Fill(stereo, frames, gate, [&](int16_t* samples) {
    size_t count = 0;
    if (!PullStereo10ms(transport_.load(std::memory_order_acquire), samples, count)) return false;
    for (size_t i = 0; i < count; ++i) {
      if (samples[i * 2] != 0 || samples[i * 2 + 1] != 0) ++received_frames_;
      if (std::abs(int(samples[i * 2]) - samples[i * 2 + 1]) > 100) ++stereo_frames_;
    }
    // The simulated phone uses the probe device. Count actual decoder pulls,
    // including silence, without counting zero padding or a missing transport.
    if (source_ == 1) headless_playout_frames_.fetch_add(count, std::memory_order_relaxed);
    return true;
  });
  if (!filled) return false;
  if (MicrophoneReturn(source_)) {
    uint64_t nonzero = 0;
    for (uint32_t i = 0; i < frames; ++i)
      if (stereo[i * 2] != 0 || stereo[i * 2 + 1] != 0) ++nonzero;
    bridge_nonzero_frames_ += nonzero;
  }
  return true;
}
}  // namespace micdrop
