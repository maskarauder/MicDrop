// SPDX-License-Identifier: MPL-2.0
//go:build darwin && cgo

package i18n

/*
#cgo darwin LDFLAGS: -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <stdlib.h>
#include <string.h>

static char* mdCopyPreferredLanguages(void) {
	CFArrayRef langs = CFLocaleCopyPreferredLanguages();
	if (langs == NULL) {
		return NULL;
	}
	CFIndex count = CFArrayGetCount(langs);
	size_t cap = 256;
	size_t len = 0;
	char* out = (char*)malloc(cap);
	if (out == NULL) {
		CFRelease(langs);
		return NULL;
	}
	out[0] = '\0';
	for (CFIndex i = 0; i < count && i < 32; i++) {
		CFStringRef s = (CFStringRef)CFArrayGetValueAtIndex(langs, i);
		if (s == NULL || CFGetTypeID(s) != CFStringGetTypeID()) {
			continue;
		}
		char item[64];
		if (!CFStringGetCString(s, item, sizeof(item), kCFStringEncodingUTF8)) {
			continue;
		}
		size_t ilen = strlen(item);
		if (ilen == 0) {
			continue;
		}
		if (len + ilen + 2 > cap) {
			size_t next = (len + ilen + 2) * 2;
			char* grown = (char*)realloc(out, next);
			if (grown == NULL) {
				break;
			}
			out = grown;
			cap = next;
		}
		if (len > 0) {
			out[len++] = '\n';
		}
		memcpy(out + len, item, ilen);
		len += ilen;
		out[len] = '\0';
	}
	CFRelease(langs);
	return out;
}
*/
import "C"

import (
	"strings"
	"unsafe"
)

func systemPreferredLanguages() []string {
	raw := C.mdCopyPreferredLanguages()
	if raw == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(raw))
	text := strings.TrimSpace(C.GoString(raw))
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}
