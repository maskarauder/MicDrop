// SPDX-License-Identifier: MPL-2.0
#include "capture.h"

#include <atomic>
#include <chrono>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <thread>

extern "C" int micdrop_macos_tap_auto_start_enabled(void);

static int format_sink(void*, const mdw_report*) { return 0; }

static int packet_sink(void* context, const float*, uint32_t, uint32_t) {
  auto* packets = static_cast<std::atomic<unsigned>*>(context);
  packets->fetch_add(1, std::memory_order_relaxed);
  return 0;
}

// The last listener can leave while the hub is configuring the shared capture.
static bool cancel_during_format() {
  struct Setup {
    mdw_cancel* cancel;
    unsigned formats = 0;
    std::atomic<unsigned> packets{0};
  } setup{mdw_cancel_create()};
  if (!setup.cancel) return false;

  mdw_error error{};
  const int rc = mdw_capture_live(
      "", setup.cancel, &setup,
      [](void* context, const mdw_report*) {
        auto* state = static_cast<Setup*>(context);
        ++state->formats;
        mdw_cancel_request(state->cancel);
        return 1;
      },
      [](void* context, const float*, uint32_t, uint32_t) {
        static_cast<Setup*>(context)->packets.fetch_add(1, std::memory_order_relaxed);
        return 0;
      },
      &error);
  mdw_cancel_free(setup.cancel);
  const unsigned packets = setup.packets.load(std::memory_order_acquire);
  if (rc == 2 && setup.formats == 1 && packets == 0) return true;
  std::fprintf(stderr, "cancel during format failed rc=%d formats=%u packets=%u msg=%s\n",
               rc, setup.formats, packets, error.message);
  return false;
}

int main() {
  if (micdrop_macos_tap_auto_start_enabled() != 0) {
    std::fprintf(stderr, "macOS process-tap aggregate must not wait for an idle writer\n");
    return 1;
  }

  const char* live = std::getenv("MICDROP_MACOS_LIVE_CAPTURE");
  if (!live || std::strcmp(live, "1") != 0) {
    return 0;
  }

  if (!cancel_during_format()) return 1;

  mdw_cancel* cancel = mdw_cancel_create();
  if (!cancel) return 1;
  mdw_error error{};
  mdw_report report{};
  mdw_recording* recording = nullptr;
  const int timed_rc = mdw_capture_run("", 1000, 0, cancel, &report, &recording, &error);
  mdw_recording_free(recording);
  if (timed_rc != 0 || report.packets == 0) {
    std::fprintf(
        stderr,
        "idle diagnostic capture failed rc=%d packets=%llu msg=%s\n",
        timed_rc,
        static_cast<unsigned long long>(report.packets),
        error.message);
    mdw_cancel_free(cancel);
    return 1;
  }

  std::atomic<unsigned> live_packets{0};
  mdw_error live_error{};
  std::thread canceller([cancel] {
    std::this_thread::sleep_for(std::chrono::milliseconds(3000));
    mdw_cancel_request(cancel);
  });
  const int live_rc = mdw_capture_live(
      "", cancel, &live_packets, format_sink, packet_sink, &live_error);
  canceller.join();
  mdw_cancel_free(cancel);
  const unsigned delivered = live_packets.load(std::memory_order_acquire);
  if (live_rc != 2 || delivered == 0) {
    std::fprintf(
        stderr,
        "idle live capture failed rc=%d packets=%u msg=%s\n",
        live_rc,
        delivered,
        live_error.message);
    return 1;
  }
  return 0;
}
