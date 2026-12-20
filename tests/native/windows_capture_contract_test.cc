#include "capture.h"
#include "bridge.h"
#include "wasapi_tuning.h"
#include <cstdio>
#include <limits>

static int pull(void*, float*, uint32_t) { return 1; }
static uint64_t gate(void*) { return 0; }
static void applied(void*, uint64_t) {}
static void status(void*, const mdw_bridge_report*) {}

static bool test_wasapi_tuning_contracts() {
  using namespace micdrop::wasapi;
  bool ok = loopback_buffer_duration_100ns(0) == kLoopbackMinBuffer100ns;
  ok = ok && loopback_buffer_duration_100ns(-100000) == kLoopbackMinBuffer100ns;
  // Standard 10 ms Windows shared-mode engine period -> 100 ms ring buffer.
  ok = ok && loopback_buffer_duration_100ns(10 * 10000) == 100 * 10000;
  // Larger engine periods scale to 4x period, capped at 500 ms without overflow.
  ok = ok && loopback_buffer_duration_100ns(30 * 10000) == 120 * 10000;
  ok = ok && loopback_buffer_duration_100ns(200 * 10000) == kLoopbackMaxBuffer100ns;
  ok = ok && loopback_buffer_duration_100ns(std::numeric_limits<int64_t>::max()) == kLoopbackMaxBuffer100ns;

  ok = ok && should_retry_default_loopback_buffer(kHresultBufferSizeError);
  ok = ok && should_retry_default_loopback_buffer(kHresultBufferSizeNotAligned);
  ok = ok && should_retry_default_loopback_buffer(kHresultInvalidArg);
  // Device invalidation / access errors must fail closed rather than retrying.
  ok = ok && !should_retry_default_loopback_buffer(0);
  ok = ok && !should_retry_default_loopback_buffer(static_cast<int32_t>(0x88890004u));
  ok = ok && !should_retry_default_loopback_buffer(static_cast<int32_t>(0x80070005u));

#ifdef _WIN32
  const HANDLE self = GetCurrentThread();
  const int before = GetThreadPriority(self);
  ok = ok && before != THREAD_PRIORITY_ERROR_RETURN;

  // Normal "Pro Audio" path: must activate either MMCSS or priority fallback
  // and cleanly restore the thread's original priority on scope exit.
  {
    AudioThreadPriority boost(L"Pro Audio");
    if (before < THREAD_PRIORITY_HIGHEST) {
      ok = ok && boost.active();
      if (boost.mode() == AudioThreadPriority::Mode::kThreadPriorityFallback) {
        ok = ok && GetThreadPriority(self) == THREAD_PRIORITY_HIGHEST;
      }
    }
  }
  ok = ok && GetThreadPriority(self) == before;

  // Unregistered MMCSS task name: forces fallback to THREAD_PRIORITY_HIGHEST
  // and verifies clean priority restoration without leaking avrt.dll handles.
  {
    AudioThreadPriority fallback(L"MicDropNonexistentMmcssTaskForTest");
    if (before < THREAD_PRIORITY_HIGHEST) {
      ok = ok && fallback.mode() == AudioThreadPriority::Mode::kThreadPriorityFallback;
      ok = ok && GetThreadPriority(self) == THREAD_PRIORITY_HIGHEST;
    }
  }
  ok = ok && GetThreadPriority(self) == before;

  // Repeated acquire/release cycles must remain stable and preserve priority.
  for (int i = 0; i < 16; ++i) {
    AudioThreadPriority cycle(L"Pro Audio");
    if (before < THREAD_PRIORITY_HIGHEST) ok = ok && cycle.active();
  }
  ok = ok && GetThreadPriority(self) == before;
#endif
  return ok;
}

int main() {
  mdw_error error{};
  mdw_report report{};
  mdw_recording* recording = nullptr;
  auto* cancel = mdw_cancel_create();
  if (!cancel) return 1;
  bool ok = mdw_capture_run("", 0, 0, cancel, &report, &recording, &error) == 1 && !recording;
  ok = ok && mdw_capture_run("", 100, 0, cancel, nullptr, &recording, &error) == 1;
  ok = ok && mdw_devices_list(nullptr, &error) == 1;
  mdw_bridge_report bridge{};
  ok = ok && mdw_input_devices_list(nullptr, &error) == 1;
  ok = ok && mdw_bridge_check("", 100, cancel, &bridge, &error) == 1;
  ok = ok && mdw_bridge_check("id", 0, cancel, &bridge, &error) == 1;
  ok = ok && mdw_bridge_check("id", 100, cancel, nullptr, &error) == 1;
  ok = ok && mdw_bridge_live("", cancel, &bridge, pull, gate, applied, status, &error) == 1;
  ok = ok && mdw_bridge_live("id", cancel, &bridge, nullptr, gate, applied, status, &error) == 1;
  mdw_cancel_request(cancel);
  // Must stop BEFORE opening any audio device, including on headless CI workers.
  ok = ok && mdw_capture_run("", 100, 0, cancel, &report, &recording, &error) == 2 && !recording;
  ok = ok && mdw_bridge_check("id", 100, cancel, &bridge, &error) == 2;
  ok = ok && mdw_bridge_live("id", cancel, &bridge, pull, gate, applied, status, &error) == 2;
  mdw_cancel_free(cancel);
  mdw_recording_free(nullptr);
  mdw_devices_free(nullptr);
  ok = ok && mdw_recording_size(nullptr) == 0 && mdw_recording_data(nullptr) == nullptr;
  ok = ok && mdw_devices_count(nullptr) == 0 && mdw_devices_get(nullptr, 0) == nullptr;
  ok = ok && test_wasapi_tuning_contracts();
  if (!ok) std::fprintf(stderr, "Windows capture ownership/argument/tuning contract failed\n");
  return ok ? 0 : 1;
}
