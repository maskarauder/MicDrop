#include "capture.h"
#include "bridge.h"
#include "pulse_status.h"
#include "wasapi_tuning.h"
#include <cstdio>
#include <cstring>
#include <limits>
#if !defined(_WIN32)
#include <sys/mman.h>
#include <unistd.h>
#endif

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

static bool test_pulse_status_contracts() {
  using micdrop::pulse::ClassifyListCallback;
  using micdrop::pulse::ListStep;
  using micdrop::pulse::LiveRendererReady;
  using micdrop::pulse::StreamOpStatus;

  StreamOpStatus pending{};
  bool ok = !pending.Succeeded();
  StreamOpStatus rejected{};
  rejected.OnDone(0);
  ok = ok && rejected.invoked && !rejected.Succeeded();
  StreamOpStatus accepted{};
  accepted.OnDone(1);
  ok = ok && accepted.invoked && accepted.Succeeded();

  // Even with a successful operation, only a live renderer can acknowledge the gate.
  ok = ok && LiveRendererReady(true, true, false, false);
  ok = ok && !LiveRendererReady(false, true, false, false);
  ok = ok && !LiveRendererReady(true, false, false, false);
  ok = ok && !LiveRendererReady(true, true, true, false);
  ok = ok && !LiveRendererReady(true, true, false, true);

  ok = ok && ClassifyListCallback(-1, false) == ListStep::kError;
  ok = ok && ClassifyListCallback(-1, true) == ListStep::kError;
  ok = ok && ClassifyListCallback(1, false) == ListStep::kEnd;
  ok = ok && ClassifyListCallback(0, false) == ListStep::kEnd;
  ok = ok && ClassifyListCallback(0, true) == ListStep::kItem;

  using micdrop::pulse::BoundedPollTimeoutUsec;
  using micdrop::pulse::DrainOutcome;
  using micdrop::pulse::kDrainPollSliceUsec;
  using micdrop::pulse::WaitStreamOperation;

  ok = ok && BoundedPollTimeoutUsec(-100) == 0;
  ok = ok && BoundedPollTimeoutUsec(0) == 0;
  ok = ok && BoundedPollTimeoutUsec(1234) == 1234;
  ok = ok && BoundedPollTimeoutUsec(kDrainPollSliceUsec + 5000) == kDrainPollSliceUsec;
  ok = ok && BoundedPollTimeoutUsec(std::numeric_limits<int64_t>::max()) == kDrainPollSliceUsec;

  // Setup waits share a single budget across server, endpoint and stream
  // callbacks. A wakeup alone neither proves readiness nor restarts the clock.
  {
    using micdrop::pulse::SetupResult;
    using micdrop::pulse::WaitForSetup;
    int64_t remaining = 100007;
    bool cancelled = false;
    bool ready = false;
    int polls = 0;
    auto run = [&](auto on_poll) {
      return WaitForSetup(
          [&]() { return cancelled; }, [&]() { return remaining; }, [&]() { return ready; },
          [&](int usec) {
            ++polls;
            if (usec <= 0 || usec > kDrainPollSliceUsec || usec > remaining) return false;
            remaining -= usec;
            return on_poll();
          });
    };
    const auto connected = run([&]() { ready = true; return true; });
    ok = ok && connected == SetupResult::kReady && polls == 1;
    ready = false;
    const auto stalled = run([]() { return true; });
    ok = ok && stalled == SetupResult::kTimeout && remaining == 0 && polls == 3;
    remaining = 10;
    const auto late = run([&]() { ready = true; return true; });
    ok = ok && late == SetupResult::kTimeout && polls == 4;
    ready = false;
    remaining = 10;
    const auto stopped = run([&]() { cancelled = true; return true; });
    ok = ok && stopped == SetupResult::kCancelled && polls == 5;
    cancelled = false;
    remaining = 100;
    const auto failed = run([]() { return false; });
    ok = ok && failed == SetupResult::kPollFailed && polls == 6;
  }

  // Stalled sink during drain: op stays running while poll wakes periodically until deadline hits.
  {
    int64_t remaining = 120000;
    int polls = 0;
    StreamOpStatus st{};
    const auto out = WaitStreamOperation(
        []() { return false; },
        [&]() { return remaining; },
        []() { return true; },
        []() { return true; },
        []() { return 0; },
        st,
        [&](int timeout_usec) {
          ++polls;
          if (timeout_usec <= 0 || timeout_usec > kDrainPollSliceUsec) return false;
          remaining -= timeout_usec;
          return true;
        });
    ok = ok && out == DrainOutcome::kTimeout && polls == 3 && remaining == 0;
  }

  // Cork, flush and restart use one budget. Unrelated dispatches during the
  // final operation cannot buy another full polling interval.
  {
    int64_t remaining = 120000;
    int polls = 0;
    auto run = [&](bool complete) {
      StreamOpStatus st{};
      return WaitStreamOperation(
          []() { return false; },
          [&]() { return remaining; },
          []() { return true; },
          []() { return true; },
          [&]() { return st.invoked ? 1 : 0; },
          st,
          [&](int timeout_usec) {
            ++polls;
            if (timeout_usec <= 0 || timeout_usec > remaining) return false;
            remaining -= timeout_usec;
            if (complete) st.OnDone(1);
            return true;
          });
    };
    ok = ok && run(true) == DrainOutcome::kSucceeded && remaining == 70000;
    ok = ok && run(true) == DrainOutcome::kSucceeded && remaining == 20000;
    ok = ok && run(false) == DrainOutcome::kTimeout && remaining == 0 && polls == 3;
  }

  // Stream moved / suspended / disconnected during drain reports unavailable.
  {
    int polls = 0;
    StreamOpStatus st{};
    const auto out = WaitStreamOperation(
        []() { return false; },
        []() { return int64_t{500000}; },
        [&]() { return polls == 0; },
        []() { return true; },
        []() { return 0; },
        st,
        [&](int) {
          ++polls;
          return true;
        });
    ok = ok && out == DrainOutcome::kUnavailable && polls == 1;
  }

  // Drain completing with success == 1 succeeds; success == 0 fails.
  {
    StreamOpStatus st{};
    int state = 0;
    const auto out = WaitStreamOperation(
        []() { return false; },
        []() { return int64_t{500000}; },
        []() { return true; },
        []() { return true; },
        [&]() { return state; },
        st,
        [&](int) {
          st.OnDone(1);
          state = 1;
          return true;
        });
    ok = ok && out == DrainOutcome::kSucceeded;
  }
  {
    StreamOpStatus st{};
    st.OnDone(0);
    const auto out = WaitStreamOperation(
        []() { return false; },
        []() { return int64_t{500000}; },
        []() { return true; },
        []() { return true; },
        []() { return 1; },
        st,
        [](int) { return true; });
    ok = ok && out == DrainOutcome::kFailed;
  }

  // A single dispatch can report a lost sink or context and also complete
  // the drain. A successful callback alone cannot certify the endpoint.
  {
    struct FinalPoll {
      bool stream_healthy, context_ready, cancelled;
      DrainOutcome expected;
    };
    constexpr FinalPoll cases[] = {
        {false, true, false, DrainOutcome::kUnavailable},
        {true, false, false, DrainOutcome::kFailed},
        {false, false, true, DrainOutcome::kCancelled},
        // An idle but ready stream still succeeds. The callback completed
        // during the poll even if the worker wakes at the deadline.
        {true, true, false, DrainOutcome::kSucceeded},
    };
    for (const auto& test : cases) {
      StreamOpStatus st{};
      int polls = 0;
      const auto out = WaitStreamOperation(
          [&]() { return polls != 0 && test.cancelled; },
          [&]() { return polls == 0 ? int64_t{50000} : int64_t{0}; },
          [&]() { return polls == 0 || test.stream_healthy; },
          [&]() { return polls == 0 || test.context_ready; },
          [&]() { return polls; },
          st,
          [&](int) {
            st.OnDone(1);
            return ++polls == 1;
          });
      if (out != test.expected || polls != 1) {
        std::fprintf(stderr, "Pulse drain final poll: expected %d, got %d in %d polls\n",
                     static_cast<int>(test.expected), static_cast<int>(out), polls);
        ok = false;
      }
    }
  }

  // Cancellation during drain stops immediately.
  {
    bool cancelled = false;
    StreamOpStatus st{};
    const auto out = WaitStreamOperation(
        [&]() { return cancelled; },
        []() { return int64_t{500000}; },
        []() { return true; },
        []() { return true; },
        []() { return 0; },
        st,
        [&](int) {
          cancelled = true;
          return true;
        });
    ok = ok && out == DrainOutcome::kCancelled;
  }
  return ok;
}

#if !defined(_WIN32)
static bool test_utf8_guard_page_contracts() {
  const long page_long = ::sysconf(_SC_PAGESIZE);
  if (page_long <= 0) return false;
  const size_t page_size = static_cast<size_t>(page_long);
  void* mapping = ::mmap(
      nullptr, 2 * page_size, PROT_READ | PROT_WRITE,
#ifdef MAP_ANONYMOUS
      MAP_PRIVATE | MAP_ANONYMOUS,
#else
      MAP_PRIVATE | MAP_ANON,
#endif
      -1, 0);
  if (mapping == MAP_FAILED) return false;
  if (::mprotect(static_cast<char*>(mapping) + page_size, page_size, PROT_NONE) != 0) {
    ::munmap(mapping, 2 * page_size);
    return false;
  }

  auto* cancel = mdw_cancel_create();
  if (!cancel) {
    ::munmap(mapping, 2 * page_size);
    return false;
  }

  // Truncated multi-byte UTF-8 sequences whose NUL sits on the last byte before
  // a PROT_NONE guard page must be rejected without reading past the NUL.
  struct Case {
    const char* bytes;
    size_t len_with_nul;
  };
  const Case cases[] = {
      {"\xE2", 2},
      {"\xF0", 2},
      {"\xF0\x90", 3},
  };
  bool ok = true;
  for (const auto& c : cases) {
    char* ptr = static_cast<char*>(mapping) + page_size - c.len_with_nul;
    std::memcpy(ptr, c.bytes, c.len_with_nul);
    mdw_bridge_report bridge{};
    mdw_error error{};
    const int rc = mdw_bridge_live(ptr, cancel, &bridge, pull, gate, applied, status, &error);
    ok = ok && rc == 1;
  }

  mdw_cancel_free(cancel);
  ::munmap(mapping, 2 * page_size);
  return ok;
}
#endif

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
  ok = ok && test_pulse_status_contracts();
#if !defined(_WIN32)
  ok = ok && test_utf8_guard_page_contracts();
#endif
  if (!ok) std::fprintf(stderr, "Windows capture ownership/argument/tuning contract failed\n");
  return ok ? 0 : 1;
}
