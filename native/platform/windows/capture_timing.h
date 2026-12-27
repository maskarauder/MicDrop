// SPDX-License-Identifier: MPL-2.0
#ifndef MICDROP_CAPTURE_TIMING_H
#define MICDROP_CAPTURE_TIMING_H

#include "capture.h"
#include "pcm.h"

namespace micdrop::pcm {
// Count the flag on the packet that carries it, before incrementing packets.
inline uint32_t discontinuity_flag(mdw_report& report, bool interrupted) {
  if (!interrupted) return 0;
  if (report.packets == 0) report.first_packet_discontinuity = 1;
  else ++report.discontinuities;
  return 1u;
}

// A missing sample time breaks the chain for both the stream and diagnostics.
inline uint32_t sample_time_flags(mdw_report& report, Positions& positions,
                                  bool valid, double sample, uint64_t qpc, uint32_t frames) {
  if (!valid || !(sample >= 0.0 && sample < 0x1p64) ||
      static_cast<uint64_t>(sample) > UINT64_MAX - frames) {
    ++report.timestamp_errors;
    positions.add(0, qpc, frames, true);
    return 4u;
  }
  const auto start = static_cast<uint64_t>(sample);
  const bool jump = positions.previous_valid && start != positions.previous_end;
  positions.add(start, qpc, frames, false);
  return discontinuity_flag(report, jump);
}
}  // namespace micdrop::pcm
#endif
