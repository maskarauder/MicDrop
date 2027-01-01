// SPDX-License-Identifier: MPL-2.0
#ifndef MICDROP_PLATFORM_PULSE_STATUS_H
#define MICDROP_PLATFORM_PULSE_STATUS_H

#include <cstdint>

namespace micdrop::pulse {

// Tracks libpulse pa_stream_success_cb_t results. PulseAudio and pipewire-pulse
// transition a failed pa_operation to PA_OPERATION_DONE after invoking the
// callback with success == 0, so PA_OPERATION_DONE alone does not prove success.
struct StreamOpStatus {
  bool invoked = false;
  int success = 0;

  void OnDone(int ok) {
    invoked = true;
    success = ok;
  }

  bool Succeeded() const { return invoked && success != 0; }
};

// A successful uncork can share a dispatch with loss of the selected sink.
inline bool LiveRendererReady(bool context_ready, bool stream_ready, bool moved, bool suspended) {
  return context_ready && stream_ready && !moved && !suspended;
}

// PulseAudio introspection callbacks report end-of-list with eol > 0 and server
// errors with eol < 0 (typically with info == nullptr).
enum class ListStep { kItem, kEnd, kError };

inline ListStep ClassifyListCallback(int eol, bool has_info) {
  if (eol < 0) return ListStep::kError;
  if (eol > 0 || !has_info) return ListStep::kEnd;
  return ListStep::kItem;
}

enum class DrainOutcome { kSucceeded, kCancelled, kTimeout, kUnavailable, kFailed };

constexpr int kDrainPollSliceUsec = 50000;

// Bounds the microsecond timeout passed to pa_mainloop_prepare so stalled
// playback writes, controls and drains wake to enforce deadlines and cancellation.
inline int BoundedPollTimeoutUsec(int64_t remaining_usec, int max_slice_usec = kDrainPollSliceUsec) {
  if (remaining_usec <= 0 || max_slice_usec <= 0) return 0;
  if (remaining_usec > static_cast<int64_t>(max_slice_usec)) return max_slice_usec;
  return static_cast<int>(remaining_usec);
}

// Drives a PulseAudio drain, cork or flush while enforcing cancellation,
// stream health (not moved/suspended/failed), context readiness, and deadline.
template <typename IsCancelled, typename RemainingUsec, typename StreamHealthy,
          typename ContextReady, typename OpState, typename PollOnce>
DrainOutcome WaitStreamOperation(
    IsCancelled&& is_cancelled,
    RemainingUsec&& remaining_usec,
    StreamHealthy&& stream_healthy,
    ContextReady&& context_ready,
    OpState&& op_state,
    const StreamOpStatus& status,
    PollOnce&& poll_once) {
  while (true) {
    if (is_cancelled()) return DrainOutcome::kCancelled;
    const int state = op_state();
    const bool done = state == 1 /* PA_OPERATION_DONE */;
    if (state == 2 /* PA_OPERATION_CANCELLED */ || (done && !status.Succeeded())) {
      return DrainOutcome::kFailed;
    }
    // The same dispatch can complete the operation and report a lost endpoint.
    // Check both before accepting success. The deadline only limits waiting.
    if (!context_ready()) return DrainOutcome::kFailed;
    if (!stream_healthy()) return DrainOutcome::kUnavailable;
    if (done) return DrainOutcome::kSucceeded;
    const int64_t rem = remaining_usec();
    if (rem <= 0) return DrainOutcome::kTimeout;
    if (!poll_once(BoundedPollTimeoutUsec(rem))) return DrainOutcome::kFailed;
  }
}

enum class SetupResult { kReady, kCancelled, kTimeout, kPollFailed };

// Each phase uses the session's original deadline. Recheck it even when
// dispatch reports readiness, since the callback can finish after expiry.
template <typename IsCancelled, typename RemainingUsec, typename Ready, typename PollOnce>
SetupResult WaitForSetup(
    IsCancelled&& is_cancelled, RemainingUsec&& remaining_usec, Ready&& ready, PollOnce&& poll_once) {
  while (true) {
    if (is_cancelled()) return SetupResult::kCancelled;
    const int slice = BoundedPollTimeoutUsec(remaining_usec());
    if (!slice) return SetupResult::kTimeout;
    if (ready()) return SetupResult::kReady;
    if (!poll_once(slice)) return is_cancelled() ? SetupResult::kCancelled : SetupResult::kPollFailed;
  }
}

}  // namespace micdrop::pulse

#endif
