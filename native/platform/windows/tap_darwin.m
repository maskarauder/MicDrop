// SPDX-License-Identifier: MPL-2.0
//go:build darwin && arm64

#include <CoreAudio/AudioHardware.h>
#include <CoreAudio/AudioHardwareTapping.h>
#include <CoreAudio/CATapDescription.h>
#include <CoreAudio/CoreAudio.h>
#include <Foundation/Foundation.h>
#include <dispatch/dispatch.h>
#include <stdatomic.h>

#if __has_feature(objc_arc)
#define MD_BRIDGE_CF(type, expr) (__bridge type)(expr)
#define MD_OBJC_RELEASE(expr) ((void)(expr))
#else
#define MD_BRIDGE_CF(type, expr) ((type)(expr))
#define MD_OBJC_RELEASE(expr) [(expr) release]
#endif

int micdrop_macos_tap_auto_start_enabled(void);

OSStatus micdrop_macos_create_tap_aggregate(
    const char* device_uid_utf8,
    AudioObjectID* out_tap,
    AudioObjectID* out_aggregate) {
  if (!device_uid_utf8 || !*device_uid_utf8 || !out_tap || !out_aggregate) {
    return kAudio_ParamError;
  }
  *out_tap = kAudioObjectUnknown;
  *out_aggregate = kAudioObjectUnknown;

  @autoreleasepool {
    if (@available(macOS 14.2, *)) {
      NSString* device_uid = [NSString stringWithUTF8String:device_uid_utf8];
      if (device_uid == nil) {
        return kAudio_ParamError;
      }

      CATapDescription* tap_desc =
          [[CATapDescription alloc] initWithProcesses:@[] andDeviceUID:device_uid withStream:0];
      if (tap_desc == nil) {
        return kAudioHardwareUnspecifiedError;
      }

      [tap_desc setMuteBehavior:CATapUnmuted];
      [tap_desc setPrivate:YES];
      [tap_desc setExclusive:YES];
      [tap_desc setName:@"MicDrop Loopback Tap"];

      AudioObjectID tap_id = kAudioObjectUnknown;
      OSStatus status = AudioHardwareCreateProcessTap(tap_desc, &tap_id);
      if (status != noErr) {
        MD_OBJC_RELEASE(tap_desc);
        return status;
      }

      NSString* tap_uid = [[tap_desc UUID] UUIDString];
      MD_OBJC_RELEASE(tap_desc);
      if (tap_uid == nil) {
        AudioHardwareDestroyProcessTap(tap_id);
        return kAudioHardwareUnspecifiedError;
      }

      NSString* agg_uid =
          [NSString stringWithFormat:@"io.micdrop.tap.%@", [[NSUUID UUID] UUIDString]];
      NSDictionary* agg_props = @{
        @kAudioAggregateDeviceNameKey : @"MicDrop Loopback Aggregate",
        @kAudioAggregateDeviceUIDKey : agg_uid,
        @kAudioAggregateDeviceTapListKey : @[ @{
          @kAudioSubTapUIDKey : tap_uid,
          @kAudioSubTapDriftCompensationKey : @YES,
        } ],
        @kAudioAggregateDeviceTapAutoStartKey : micdrop_macos_tap_auto_start_enabled() ? @YES : @NO,
        @kAudioAggregateDeviceIsPrivateKey : @YES,
      };

      AudioObjectID aggregate_id = kAudioObjectUnknown;
      status = AudioHardwareCreateAggregateDevice(
          MD_BRIDGE_CF(CFDictionaryRef, agg_props), &aggregate_id);
      if (status != noErr) {
        AudioHardwareDestroyProcessTap(tap_id);
        return status;
      }

      *out_tap = tap_id;
      *out_aggregate = aggregate_id;
      return noErr;
    }
    return kAudioHardwareUnsupportedOperationError;
  }
}

int micdrop_macos_tap_auto_start_enabled(void) {
  // Keep the aggregate IOProc running while the selected output is idle.
  // Auto-start waits for a tapped writer, so a silent Mac delivers no packets
  // and live capture fails closed after two seconds with a permission error.
  return 0;
}

void micdrop_macos_destroy_tap_aggregate(AudioObjectID tap_id, AudioObjectID aggregate_id) {
  @autoreleasepool {
    if (aggregate_id != kAudioObjectUnknown) {
      AudioHardwareDestroyAggregateDevice(aggregate_id);
    }
    if (@available(macOS 14.2, *)) {
      if (tap_id != kAudioObjectUnknown) {
        AudioHardwareDestroyProcessTap(tap_id);
      }
    }
  }
}

@interface MicDropAliveFlag : NSObject {
 @private
  atomic_int _invalidated;
}
- (BOOL)isInvalidated;
- (void)markInvalidated;
@end

@implementation MicDropAliveFlag

- (instancetype)init {
  self = [super init];
  if (self != nil) {
    atomic_init(&_invalidated, 0);
  }
  return self;
}

- (BOOL)isInvalidated {
  return atomic_load_explicit(&_invalidated, memory_order_acquire) != 0;
}

- (void)markInvalidated {
  atomic_store_explicit(&_invalidated, 1, memory_order_release);
}

@end

@interface MicDropAliveListener : NSObject {
 @private
  AudioObjectID _device;
  dispatch_queue_t _queue;
  AudioObjectPropertyListenerBlock _block;
  MicDropAliveFlag* _flag;
  BOOL _registered;
}
- (instancetype)initWithDevice:(AudioObjectID)device;
- (BOOL)isInvalidated;
- (void)stop;
@end

@implementation MicDropAliveListener

- (instancetype)initWithDevice:(AudioObjectID)device {
  self = [super init];
  if (self == nil) {
    return nil;
  }
  _device = device;
  _flag = [[MicDropAliveFlag alloc] init];
  if (_flag == nil) {
    MD_OBJC_RELEASE(self);
    return nil;
  }
  AudioObjectPropertyAddress addr = {
      kAudioDevicePropertyDeviceIsAlive,
      kAudioObjectPropertyScopeGlobal,
      kAudioObjectPropertyElementMain,
  };
  if (device != kAudioObjectUnknown && AudioObjectHasProperty(device, &addr)) {
    _queue = dispatch_queue_create("io.micdrop.alive", DISPATCH_QUEUE_SERIAL);
    if (_queue != NULL) {
      // Capture only the standalone ref-counted flag (never self) so a late HAL
      // callback snapshotted before AudioObjectRemovePropertyListenerBlock
      // cannot UAF self or create a retain cycle under either MRC or ARC.
      MicDropAliveFlag* flag = _flag;
      AudioObjectPropertyListenerBlock listenerBlock =
          ^(UInt32 inNumberAddresses, const AudioObjectPropertyAddress* inAddresses) {
            (void)inNumberAddresses;
            (void)inAddresses;
            UInt32 alive = 0;
            UInt32 size = sizeof(alive);
            AudioObjectPropertyAddress queryAddr = {
                kAudioDevicePropertyDeviceIsAlive,
                kAudioObjectPropertyScopeGlobal,
                kAudioObjectPropertyElementMain,
            };
            if (AudioObjectGetPropertyData(device, &queryAddr, 0, NULL, &size, &alive) != noErr ||
                alive == 0) {
              [flag markInvalidated];
            }
          };
      _block = [listenerBlock copy];
      if (AudioObjectAddPropertyListenerBlock(device, &addr, _queue, _block) == noErr) {
        _registered = YES;
      } else {
        MD_OBJC_RELEASE(_block);
        _block = nil;
#if !__has_feature(objc_arc)
        dispatch_release(_queue);
#endif
        _queue = NULL;
      }
    }
  }
  return self;
}

- (BOOL)isInvalidated {
  return [_flag isInvalidated];
}

- (void)stop {
  if (_registered && _queue != NULL && _block != nil) {
    AudioObjectPropertyAddress addr = {
        kAudioDevicePropertyDeviceIsAlive,
        kAudioObjectPropertyScopeGlobal,
        kAudioObjectPropertyElementMain,
    };
    AudioObjectRemovePropertyListenerBlock(_device, &addr, _queue, _block);
    // Synchronously drain any already-queued listener block before releasing resources.
    dispatch_sync(_queue, ^{
    });
    _registered = NO;
  }
  if (_block != nil) {
    MD_OBJC_RELEASE(_block);
    _block = nil;
  }
  if (_queue != NULL) {
#if !__has_feature(objc_arc)
    dispatch_release(_queue);
#endif
    _queue = NULL;
  }
}

- (void)dealloc {
  [self stop];
  MD_OBJC_RELEASE(_flag);
  _flag = nil;
#if !__has_feature(objc_arc)
  [super dealloc];
#endif
}

@end

void* micdrop_macos_alive_listener_create(AudioObjectID device) {
  @autoreleasepool {
    MicDropAliveListener* listener = [[MicDropAliveListener alloc] initWithDevice:device];
    if (listener == nil) {
      return NULL;
    }
#if __has_feature(objc_arc)
    return (void*)CFBridgingRetain(listener);
#else
    return (void*)listener;
#endif
  }
}

int micdrop_macos_alive_listener_is_invalidated(void* handle) {
  if (handle == NULL) {
    return 0;
  }
  @autoreleasepool {
#if __has_feature(objc_arc)
    MicDropAliveListener* listener = (__bridge MicDropAliveListener*)handle;
#else
    MicDropAliveListener* listener = (MicDropAliveListener*)handle;
#endif
    return [listener isInvalidated] ? 1 : 0;
  }
}

void micdrop_macos_alive_listener_destroy(void* handle) {
  if (handle == NULL) {
    return;
  }
  @autoreleasepool {
#if __has_feature(objc_arc)
    MicDropAliveListener* listener = (MicDropAliveListener*)CFBridgingRelease(handle);
    [listener stop];
#else
    MicDropAliveListener* listener = (MicDropAliveListener*)handle;
    [listener stop];
    [listener release];
#endif
  }
}
