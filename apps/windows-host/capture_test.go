package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	windowsaudio "github.com/maskarauder/MicDrop/native/platform/windows"
)

func TestCaptureNoRecordingByDefault(t *testing.T) {
	var output, progress bytes.Buffer
	fn := func(_ context.Context, c windowsaudio.Config) (windowsaudio.Report, []byte, error) {
		if c.Record || c.EndpointID != "chosen-output" || c.Duration != 2*time.Second {
			t.Fatalf("unexpected capture config: %+v", c)
		}
		return windowsaudio.Report{Frames: 10, Levels: []windowsaudio.Level{{Peak: 0.5}}}, nil, nil
	}
	if code := runCapture(context.Background(), []string{"--device", "chosen-output", "--duration", "2s"}, &output, &progress, fn); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !bytes.Contains(progress.Bytes(), []byte("desktop audio for 2s")) {
		t.Errorf("capture progress: %s", progress.String())
	}
	var report map[string]any
	if err := json.Unmarshal(output.Bytes(), &report); err != nil || report["frames"] != float64(10) || report["wav_file"] != nil {
		t.Fatalf("JSON report: %s; %v", output.String(), err)
	}
}

func TestCaptureRecordingPreservesFormatAndNeverOverwrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "capture.wav")
	pcm := []byte{0, 1, 0, 2, 0, 3, 0, 4, 0, 5, 0, 6, 0, 7, 0, 8, 0, 9, 0, 10, 0, 11, 0, 12}
	called := 0
	fn := func(_ context.Context, c windowsaudio.Config) (windowsaudio.Report, []byte, error) {
		called++
		if !c.Record {
			t.Fatal("recording intent lost")
		}
		return windowsaudio.Report{Frames: 2, Format: windowsaudio.Format{SampleRate: 44100, Channels: 6, ChannelMask: 0x3f}}, pcm, nil
	}
	args := []string{"--output", path}
	if runCapture(context.Background(), args, io.Discard, io.Discard, fn) != 0 {
		t.Fatal("capture failed")
	}
	wav, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(wav) != 68+len(pcm) || string(wav[:4]) != "RIFF" || string(wav[60:64]) != "data" ||
		binary.LittleEndian.Uint32(wav[4:]) != uint32(len(wav)-8) ||
		binary.LittleEndian.Uint16(wav[20:]) != 0xfffe || binary.LittleEndian.Uint16(wav[22:]) != 6 ||
		binary.LittleEndian.Uint32(wav[24:]) != 44100 || binary.LittleEndian.Uint32(wav[40:]) != 0x3f ||
		binary.LittleEndian.Uint32(wav[64:]) != uint32(len(pcm)) || !bytes.Equal(wav[68:], pcm) {
		t.Fatalf("bad multichannel WAV: %v", wav)
	}
	if runCapture(context.Background(), args, io.Discard, io.Discard, fn) != 1 || called != 1 {
		t.Fatal("existing file must fail before opening audio device")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(wav, after) {
		t.Fatal("existing recording changed")
	}
}

func TestCaptureFailureRemovesReservedFile(t *testing.T) {
	for _, reason := range []string{"native error", "canceled", "no packets", "bad PCM"} {
		t.Run(reason, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "capture.wav")
			fn := func(context.Context, windowsaudio.Config) (windowsaudio.Report, []byte, error) {
				switch reason {
				case "native error":
					return windowsaudio.Report{}, nil, errors.New("device invalidated")
				case "canceled":
					return windowsaudio.Report{}, nil, context.Canceled
				case "bad PCM":
					return windowsaudio.Report{Frames: 1, Format: windowsaudio.Format{SampleRate: 48000, Channels: 2}}, []byte{0}, nil
				default:
					return windowsaudio.Report{}, nil, nil
				}
			}
			if runCapture(context.Background(), []string{"--output", path}, io.Discard, io.Discard, fn) != 1 {
				t.Fatal("failure was hidden")
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("partial file left behind: %v", err)
			}
		})
	}
}

func TestCapturePreservesChangedOutput(t *testing.T) {
	for _, change := range []string{"filled", "replaced"} {
		for _, end := range []string{"canceled", "completed"} {
			t.Run(change+"/"+end, func(t *testing.T) {
				if change == "replaced" && runtime.GOOS == "windows" {
					t.Skip("Windows prevents renaming the open reservation")
				}
				path := filepath.Join(t.TempDir(), "take.wav")
				other := bytes.Repeat([]byte{17}, 500)
				fn := func(context.Context, windowsaudio.Config) (windowsaudio.Report, []byte, error) {
					if change == "replaced" {
						if err := os.Rename(path, path+".moved"); err != nil {
							t.Fatal(err)
						}
						other = nil // Even an empty replacement must survive.
					}
					if err := os.WriteFile(path, other, 0600); err != nil {
						t.Fatal(err)
					}
					if end == "canceled" {
						return windowsaudio.Report{}, nil, context.Canceled
					}
					return windowsaudio.Report{Frames: 2, Format: windowsaudio.Format{SampleRate: 48000, Channels: 2}}, make([]byte, 8), nil
				}
				var stdout bytes.Buffer
				code := runCapture(context.Background(), []string{"--output", path}, &stdout, io.Discard, fn)
				got, err := os.ReadFile(path)
				if code != 1 || stdout.Len() != 0 || err != nil || !bytes.Equal(got, other) {
					t.Fatalf("changed output: exit %d, report bytes=%d, preserved=%v, err=%v", code, stdout.Len(), err == nil && bytes.Equal(got, other), err)
				}
			})
		}
	}
}

func TestCaptureOutputCleansUpOnlyItsOwnPartialWrite(t *testing.T) {
	for _, extra := range []string{"", "other content"} {
		path := filepath.Join(t.TempDir(), "partial.wav")
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		initial, err := file.Stat()
		if err != nil {
			t.Fatal(err)
		}
		out := captureOutput{file: file, initial: initial}
		if _, err := out.Write([]byte("RIFF")); err != nil {
			t.Fatal(err)
		}
		if extra != "" {
			if err := os.WriteFile(path, []byte(extra), 0600); err != nil {
				t.Fatal(err)
			}
		}
		out.cleanup()
		got, err := os.ReadFile(path)
		if extra == "" {
			if !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("partial recording left after cleanup: %v", err)
			}
		} else if err != nil || string(got) != extra {
			t.Fatalf("unrelated content lost after cleanup: got %q, %v", got, err)
		}
	}
}

func TestCaptureCanceledWhileReturningPCM(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	path := filepath.Join(t.TempDir(), "take.wav")
	fn := func(context.Context, windowsaudio.Config) (windowsaudio.Report, []byte, error) {
		cancel()
		return windowsaudio.Report{Frames: 2, Format: windowsaudio.Format{SampleRate: 48000, Channels: 2}}, make([]byte, 8), nil
	}
	code := runCapture(ctx, []string{"--output", path}, io.Discard, io.Discard, fn)
	if _, err := os.Stat(path); code != 1 || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("late cancellation produced a recording: exit %d, stat %v", code, err)
	}
}

func TestCaptureArgumentsAndWriteErrors(t *testing.T) {
	fn := func(context.Context, windowsaudio.Config) (windowsaudio.Report, []byte, error) {
		t.Fatal("invalid arguments opened a device")
		return windowsaudio.Report{}, nil, nil
	}
	for _, args := range [][]string{{"--duration", "0s"}, {"--duration", "2m"}, {"--duration", "100.5ms"}, {"extra"}, {"--unknown"}} {
		if runCapture(context.Background(), args, io.Discard, io.Discard, fn) != 2 {
			t.Fatalf("accepted %v", args)
		}
	}
	if err := writeCaptureWAV(shortWriter{}, windowsaudio.Format{SampleRate: 48000, Channels: 2}, 1, make([]byte, 4)); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("lost write error: %v", err)
	}
}
