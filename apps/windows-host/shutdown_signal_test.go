package main

import (
	"os"
	"reflect"
	"runtime"
	"syscall"
	"testing"
)

func TestHostShutdownSignalsScopeTerminationToContextCommands(t *testing.T) {
	interruptOnly := []os.Signal{os.Interrupt}
	graceful := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if runtime.GOOS != "windows" {
		graceful = append(graceful, syscall.SIGHUP)
	}

	cases := []struct {
		name string
		arg0 string
		args []string
		goos string
		want []os.Signal
	}{
		{name: "stream", arg0: "micdrop-host", args: []string{"stream", "--host", "192.0.2.1"}, goos: "linux", want: graceful},
		{name: "capture", arg0: "micdrop-host", args: []string{"capture"}, goos: "linux", want: graceful},
		{name: "bridge-check", arg0: "windows-host.exe", args: []string{"bridge-check", "--render-device", "cable"}, goos: "windows", want: graceful},
		{name: "usage", arg0: "micdrop-host", args: nil, goos: "linux", want: interruptOnly},
		{name: "version", arg0: "micdrop-host", args: []string{"version"}, goos: "linux", want: interruptOnly},
		{name: "doctor", arg0: "micdrop-host", args: []string{"doctor"}, goos: "linux", want: interruptOnly},
		{name: "devices", arg0: "micdrop-host", args: []string{"devices"}, goos: "linux", want: interruptOnly},
		{name: "bridge-devices", arg0: "micdrop-host", args: []string{"bridge-devices"}, goos: "linux", want: interruptOnly},
		{name: "rtc-check", arg0: "micdrop-host", args: []string{"rtc-check"}, goos: "linux", want: interruptOnly},
		{name: "identity", arg0: "micdrop-host", args: []string{"identity", "status"}, goos: "linux", want: interruptOnly},
		{name: "remote", arg0: "micdrop-host", args: []string{"remote", "status"}, goos: "linux", want: interruptOnly},
		{name: "tone", arg0: "micdrop-host", args: []string{"tone", "--output", "out.wav"}, goos: "linux", want: interruptOnly},
		{name: "desktop", arg0: "micdrop-host", args: []string{"desktop"}, goos: "linux", want: interruptOnly},
		{name: "desktop background", arg0: "micdrop-host", args: []string{"desktop", "--background"}, goos: "linux", want: interruptOnly},
		{name: "windows default desktop", arg0: `C:\Program Files\MicDrop\MicDrop.exe`, args: nil, goos: "windows", want: interruptOnly},
		{name: "macos default desktop", arg0: "/Applications/MicDrop.app/Contents/MacOS/MicDrop", args: []string{"-psn_0_12345"}, goos: "darwin", want: interruptOnly},
		{name: "macos background desktop", arg0: "/Applications/MicDrop.app/Contents/MacOS/MicDrop", args: []string{"--background"}, goos: "darwin", want: interruptOnly},
		{name: "linux default desktop", arg0: "/usr/bin/micdrop-desktop", args: []string{"--background"}, goos: "linux", want: interruptOnly},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resolved := defaultArgs(tc.arg0, tc.args, tc.goos)
			got := hostShutdownSignals(resolved)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("hostShutdownSignals(%v) = %v, want %v", resolved, got, tc.want)
			}
		})
	}
}
