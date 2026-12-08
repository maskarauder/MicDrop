// SPDX-License-Identifier: MPL-2.0
//go:build !windows

package updater

import (
	"context"
	"errors"
)

// CanInstall reports whether one-click in-app installer execution is supported
// on this platform. macOS and Linux open the verified GitHub Release page.
func CanInstall() bool {
	return false
}

// DownloadAndInstall is supported only on signed per-user Windows installations.
func (c *Client) DownloadAndInstall(_ context.Context, _ Release, _ func(string)) error {
	return errors.New("in-app installation is available on installed Windows copies; open the release page to download")
}
