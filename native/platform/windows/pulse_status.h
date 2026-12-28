// SPDX-License-Identifier: MPL-2.0
#ifndef MICDROP_PLATFORM_PULSE_STATUS_H
#define MICDROP_PLATFORM_PULSE_STATUS_H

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

// PulseAudio introspection callbacks report end-of-list with eol > 0 and server
// errors with eol < 0 (typically with info == nullptr).
enum class ListStep { kItem, kEnd, kError };

inline ListStep ClassifyListCallback(int eol, bool has_info) {
  if (eol < 0) return ListStep::kError;
  if (eol > 0 || !has_info) return ListStep::kEnd;
  return ListStep::kItem;
}

}  // namespace micdrop::pulse

#endif
