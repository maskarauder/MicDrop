package diagnostics

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"
)

var sessionLogName = regexp.MustCompile(`^micdrop-([0-9]{8}T[0-9]{6}Z)-[0-9]+\.jsonl$`)
var openLogs = struct {
	sync.Mutex
	paths map[string]bool
}{paths: make(map[string]bool)}

func trackLog(path string, active bool) {
	openLogs.Lock()
	defer openLogs.Unlock()
	if active {
		openLogs.paths[path] = true
	} else {
		delete(openLogs.paths, path)
	}
}

func logIsOpen(path string) bool {
	openLogs.Lock()
	defer openLogs.Unlock()
	return openLogs.paths[path]
}

// Retention has one worker and coalesces requests. Directory scans/deletes never
// run on the audio thread or inside a session/control callback.
type Retention struct {
	requests chan struct{}
	done     chan struct{}
}

func NewRetention(ctx context.Context, directory string, keep int, warn func(error)) *Retention {
	if keep <= 0 {
		return nil
	}
	r := &Retention{requests: make(chan struct{}, 1), done: make(chan struct{})}
	go func() {
		defer close(r.done)
		warned := false
		for {
			select {
			case <-ctx.Done():
				return
			case <-r.requests:
				if err := pruneLogs(ctx, directory, keep); err != nil && ctx.Err() == nil && !errors.Is(err, context.Canceled) && !warned {
					warned = true
					if warn != nil {
						warn(err)
					}
				}
			}
		}
	}()
	r.Request()
	return r
}

func (r *Retention) Request() {
	if r != nil {
		select {
		case r.requests <- struct{}{}:
		default:
		}
	}
}

// Wait blocks until the background retention worker has exited after ctx cancellation.
func (r *Retention) Wait() {
	if r != nil {
		<-r.done
	}
}

// Read the identity and header from the same handle. On Windows an Lstat
// result may defer its identity lookup until the path has been replaced.
func sessionLogStart(path string) (time.Time, os.FileInfo) {
	file, err := openLogForRetention(path)
	if err != nil {
		return time.Time{}, nil
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return time.Time{}, nil
	}
	line, err := bufio.NewReader(io.LimitReader(file, 16384)).ReadBytes('\n')
	if err != nil {
		return time.Time{}, nil
	}
	var header struct {
		Type     string `json:"type"`
		HostTime string `json:"host_time"`
		Details  struct {
			Schema int `json:"schema_version"`
		} `json:"details"`
	}
	if json.Unmarshal(line, &header) != nil || header.Type != "session_start" || header.Details.Schema != 1 {
		return time.Time{}, nil
	}
	started, _ := time.Parse(time.RFC3339Nano, header.HostTime)
	return started, info
}

func unchangedLog(scanned, current os.FileInfo) bool {
	return current.Mode().IsRegular() && os.SameFile(scanned, current) &&
		current.Size() == scanned.Size() && current.ModTime().Equal(scanned.ModTime())
}

func pruneLogs(ctx context.Context, directory string, keep int) error {
	if keep <= 0 {
		return nil
	}
	directory, err := filepath.Abs(directory)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	type candidate struct {
		path   string
		info   os.FileInfo
		date   time.Time
		active bool
	}
	var logs []candidate
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		parts := sessionLogName.FindStringSubmatch(entry.Name())
		if parts == nil || !entry.Type().IsRegular() {
			continue
		}
		date, err := time.Parse("20060102T150405Z", parts[1])
		if err != nil {
			continue
		}
		path := filepath.Join(directory, entry.Name())
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		// Registration protects an open file. Only a complete header
		// should displace a readable log if the first write fails.
		active := logIsOpen(path)
		started, info := sessionLogStart(path)
		if info == nil {
			continue
		}
		// Several phones can connect in the same filename second. A longer
		// call writes later, so modification time is only a last resort.
		if started.Truncate(time.Second).Equal(date) {
			date = started
		}
		logs = append(logs, candidate{path, info, date, active})
	}
	sort.Slice(logs, func(i, j int) bool {
		if !logs[i].date.Equal(logs[j].date) {
			return logs[i].date.After(logs[j].date)
		}
		if !logs[i].info.ModTime().Equal(logs[j].info.ModTime()) {
			return logs[i].info.ModTime().After(logs[j].info.ModTime())
		}
		return logs[i].path > logs[j].path
	})
	var failure error
	for i := keep; i < len(logs); i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		file := logs[i]
		if logIsOpen(file.path) || file.active {
			continue // Active sessions may temporarily exceed the limit.
		}
		info, err := os.Lstat(file.path)
		if err != nil || !unchangedLog(file.info, info) {
			continue
		}
		if err := removeInactiveLog(file.path, file.info); err != nil && !errors.Is(err, os.ErrNotExist) {
			failure = err // On Windows, an open log in another host is protected too.
		}
	}
	return failure
}
