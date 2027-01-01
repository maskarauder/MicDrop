// SPDX-License-Identifier: MPL-2.0
#ifndef MICDROP_WINDOWS_WASAPI_TUNING_H
#define MICDROP_WINDOWS_WASAPI_TUNING_H

#include <algorithm>
#include <cstdint>
#include <cstring>

#ifdef _WIN32
#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#ifndef NOMINMAX
#define NOMINMAX
#endif
#include <windows.h>

#ifndef LOAD_LIBRARY_SEARCH_SYSTEM32
#define LOAD_LIBRARY_SEARCH_SYSTEM32 0x00000800
#endif
#endif

namespace micdrop::wasapi {

// Shared-mode event-driven loopback drains every engine period (typically
// 10 ms), so requesting a 100 ms OS ring buffer adds no normal-case latency
// while absorbing transient Windows scheduling spikes without dropping frames.
inline constexpr int64_t kLoopbackMinBuffer100ns = 100 * 10000;  // 100 ms
inline constexpr int64_t kLoopbackMaxBuffer100ns = 500 * 10000;  // 500 ms

inline constexpr int32_t kHresultBufferSizeError = static_cast<int32_t>(0x88890016u);
inline constexpr int32_t kHresultBufferSizeNotAligned = static_cast<int32_t>(0x88890019u);
inline constexpr int32_t kHresultInvalidArg = static_cast<int32_t>(0x80070057u);

inline constexpr int64_t loopback_buffer_duration_100ns(int64_t default_period_100ns) noexcept {
  if (default_period_100ns <= 0) return kLoopbackMinBuffer100ns;
  const int64_t clamped_period = std::min<int64_t>(default_period_100ns, kLoopbackMaxBuffer100ns / 4);
  return std::clamp<int64_t>(clamped_period * 4, kLoopbackMinBuffer100ns, kLoopbackMaxBuffer100ns);
}

inline constexpr bool should_retry_default_loopback_buffer(int32_t hresult) noexcept {
  return hresult == kHresultBufferSizeError ||
         hresult == kHresultBufferSizeNotAligned ||
         hresult == kHresultInvalidArg;
}

// A timed-out Unmute can roll back while a stopped client is being filled.
// Another phone can keep the mixer alive or enable it again in the meantime.
// Compare the entire gate revision before starting the queued samples.
template<class Cancelled, class Gate, class Reset, class Write>
bool prefill_live_renderer(uint64_t& revision, Cancelled&& cancelled, Gate&& gate,
                           Reset&& reset, Write&& write) {
  for (;;) {
    // Stop or Reset may have taken time. Pull only for the latest gate.
    if (cancelled()) return false;
    revision = gate();
    write();
    if (cancelled()) return false;
    if (gate() == revision) return true;
    reset();
  }
}

// A control can be cancelled while the worker is submitting its first buffer,
// starting the renderer or checking the queue. Only acknowledge after all three.
// Start and queue errors propagate to the caller's normal cleanup path.
template<class Cancelled, class Start, class ReadQueue>
bool start_live_renderer(Cancelled&& cancelled, Start&& start, ReadQueue&& read_queue) {
  if (cancelled()) return false;
  start();
  if (cancelled()) return false;
  read_queue();
  return !cancelled();
}

#ifdef _WIN32
// Registers the current OS audio thread with Windows MMCSS ("Pro Audio") via
// System32's avrt.dll, falling back to THREAD_PRIORITY_HIGHEST if MMCSS is
// unavailable (for example on stripped server SKUs), and restores the thread's
// prior state on scope exit.
class AudioThreadPriority {
 public:
  enum class Mode {
    kNone,
    kMmcss,
    kThreadPriorityFallback,
  };

  explicit AudioThreadPriority(const wchar_t* task_name = L"Pro Audio") noexcept {
    if (task_name && *task_name) {
      avrt_module_ = LoadLibraryExW(L"avrt.dll", nullptr, LOAD_LIBRARY_SEARCH_SYSTEM32);
      if (avrt_module_) {
        const auto set_fn = load_proc<AvSetMmThreadCharacteristicsWFn>(
            avrt_module_, "AvSetMmThreadCharacteristicsW");
        revert_fn_ = load_proc<AvRevertMmThreadCharacteristicsFn>(
            avrt_module_, "AvRevertMmThreadCharacteristics");
        if (set_fn && revert_fn_) {
          DWORD task_index = 0;
          avrt_handle_ = set_fn(task_name, &task_index);
          if (avrt_handle_) {
            mode_ = Mode::kMmcss;
            return;
          }
        }
        FreeLibrary(avrt_module_);
        avrt_module_ = nullptr;
        revert_fn_ = nullptr;
      }
    }

    const HANDLE thread = GetCurrentThread();
    const int current = GetThreadPriority(thread);
    if (current != THREAD_PRIORITY_ERROR_RETURN && current < THREAD_PRIORITY_HIGHEST) {
      if (SetThreadPriority(thread, THREAD_PRIORITY_HIGHEST) != 0) {
        previous_priority_ = current;
        mode_ = Mode::kThreadPriorityFallback;
      }
    }
  }

  ~AudioThreadPriority() {
    if (mode_ == Mode::kMmcss) {
      if (revert_fn_ && avrt_handle_) revert_fn_(avrt_handle_);
      if (avrt_module_) FreeLibrary(avrt_module_);
    } else if (mode_ == Mode::kThreadPriorityFallback) {
      SetThreadPriority(GetCurrentThread(), previous_priority_);
    }
  }

  AudioThreadPriority(const AudioThreadPriority&) = delete;
  AudioThreadPriority& operator=(const AudioThreadPriority&) = delete;

  Mode mode() const noexcept { return mode_; }
  bool active() const noexcept { return mode_ != Mode::kNone; }

 private:
  using AvSetMmThreadCharacteristicsWFn = HANDLE(WINAPI*)(LPCWSTR, LPDWORD);
  using AvRevertMmThreadCharacteristicsFn = BOOL(WINAPI*)(HANDLE);

  template <typename Fn>
  static Fn load_proc(HMODULE module, const char* name) noexcept {
    const FARPROC raw = GetProcAddress(module, name);
    Fn fn = nullptr;
    static_assert(sizeof(fn) == sizeof(raw));
    std::memcpy(&fn, &raw, sizeof(fn));
    return fn;
  }

  Mode mode_ = Mode::kNone;
  HMODULE avrt_module_ = nullptr;
  AvRevertMmThreadCharacteristicsFn revert_fn_ = nullptr;
  HANDLE avrt_handle_ = nullptr;
  int previous_priority_ = THREAD_PRIORITY_NORMAL;
};
#endif

}  // namespace micdrop::wasapi

#endif
