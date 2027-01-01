// SPDX-License-Identifier: MPL-2.0
//go:build !windows && !(darwin && cgo)

package i18n

import "os"

func systemPreferredLanguages() []string {
	return parsePOSIXLocales(os.Getenv)
}
