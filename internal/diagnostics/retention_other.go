// SPDX-License-Identifier: MPL-2.0
//go:build !darwin && !linux

package diagnostics

import "os"

func openLogForRetention(path string) (*os.File, error) { return os.Open(path) }

// Windows already prevents deleting a file held open by a log writer.
func protectActiveLog(*os.File) error { return nil }

func removeInactiveLog(path string, _ os.FileInfo) error { return os.Remove(path) }
