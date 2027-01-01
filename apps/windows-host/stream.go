package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/maskarauder/MicDrop/internal/desktop"
	"github.com/maskarauder/MicDrop/internal/diagnostics"
	"github.com/maskarauder/MicDrop/internal/discovery"
	"github.com/maskarauder/MicDrop/internal/i18n"
	"github.com/maskarauder/MicDrop/internal/pairing"
	"github.com/maskarauder/MicDrop/internal/rendezvous"
	"github.com/maskarauder/MicDrop/internal/rtc"
	"github.com/maskarauder/MicDrop/internal/session"
	windowsaudio "github.com/maskarauder/MicDrop/native/platform/windows"
)

func runStream(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return runStreamControlled(ctx, args, stdout, stderr, nil)
}

// flag.Int treats a leading zero as octal. A padded decimal count such as
// 010 would silently prune two more logs than the desktop setting does.
func streamNumberFlag(flags *flag.FlagSet, name string, value int, usage string) *int {
	flags.Func(name, usage, func(raw string) error {
		digits := raw
		if len(digits) > 0 && (digits[0] == '+' || digits[0] == '-') {
			digits = digits[1:]
		}
		base := 0 // Keep explicit prefixes and unpadded numbers such as 9_844.
		if len(digits) > 1 && digits[0] == '0' && (digits[1] == '_' || (digits[1] >= '0' && digits[1] <= '9')) {
			base = 10
		}
		n, err := strconv.ParseInt(raw, base, strconv.IntSize)
		if err == nil {
			value = int(n)
		}
		return err
	})
	return &value
}

// Resolve the default before the native registry looks up a shared capture.
// Keep the saved selection unchanged so the next offer gets a fresh snapshot.
func sessionCaptureDevice(ctx context.Context, source diagnostics.Source, settings desktop.Settings, ui *desktopStream, list func() ([]desktop.AudioDevice, error)) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	loopback := source == diagnostics.DesktopCapture || source == diagnostics.DuplexCapture
	if !loopback && ui == nil {
		return settings.CaptureDevice, nil
	}
	devices, err := list()
	// Stop waits for every in-flight factory. If it arrived during this
	// synchronous lookup, don't start a new native peer on the way out.
	if stopped := ctx.Err(); stopped != nil {
		return "", stopped
	}
	if err != nil {
		return "", err
	}
	microphoneReturn := source == diagnostics.PhoneMicrophone || source == diagnostics.DuplexCapture || source == diagnostics.DuplexProbe
	return desktop.ResolveSessionCapture(settings, devices, loopback, microphoneReturn)
}

func (ui *desktopStream) openSessionLog(directory string, source diagnostics.Source, started time.Time, stderr io.Writer) (*diagnostics.Log, string) {
	recorder, path, err := diagnostics.CreateInDirectory(directory, source, started)
	if err != nil {
		fmt.Fprintln(stderr, "Could not create the combined log. Audio can continue. On your phone, open Diagnostics and select Copy last stream report.")
		ui.emit(desktop.Event{Kind: "log_incomplete"})
	}
	return recorder, path
}

func (ui *desktopStream) sessionLogIncomplete(stderr io.Writer) {
	fmt.Fprintln(stderr, "Combined log incomplete. On your phone, open Diagnostics and select Copy last stream report.")
	ui.emit(desktop.Event{Kind: "log_incomplete"})
}

func reportSessionLog(path, reason string, incomplete bool, logError error, stdout, stderr io.Writer) {
	switch {
	case path == "":
		return // Logging was disabled or creation already reported a failure.
	case logError != nil:
		fmt.Fprintln(stderr, logError)
		fmt.Fprintln(stdout, "Combined session log (finalization incomplete):", path)
	case incomplete:
		fmt.Fprintln(stdout, "Combined session log (missing records):", path)
	default:
		fmt.Fprintln(stdout, "Combined session log finalized:", path)
		switch reason {
		case "offer_failed":
			fmt.Fprintln(stderr, "Check the combined log for offer_failure and host ICE gathering details.")
		case "microphone_bridge_failed":
			fmt.Fprintln(stderr, "Check the combined log for the final host status.")
		}
	}
}

func (ui *desktopStream) startDiscovery(ip net.IP, port int, key string,
	start func(ip net.IP, port int, key, adapter string) (*discovery.Advertisement, error),
) (*discovery.Advertisement, string) {
	var adapter string
	if ui != nil {
		adapter = ui.Interface
	}
	ad, err := start(ip, port, key, adapter)
	if err == nil {
		return ad, ""
	}
	if errors.Is(err, discovery.ErrAdapterMismatch) {
		if ui != nil {
			return nil, i18n.T("connection.lan_discovery_mismatch")
		}
		return nil, "LAN discovery off. Stop and choose a unique LAN address."
	}
	if ui == nil {
		return nil, "LAN discovery unavailable. Try QR/manual setup or check multicast and Private-network firewall access."
	}
	return nil, i18n.T("connection.lan_discovery_unavailable")
}

func runStreamControlled(ctx context.Context, args []string, stdout, stderr io.Writer, ui *desktopStream) int {
	if ctx.Err() != nil {
		return 0
	}
	flags := flag.NewFlagSet("stream", flag.ContinueOnError)
	flags.SetOutput(stderr)
	host := flags.String("host", "", "this computer's private LAN IPv4 address")
	port := streamNumberFlag(flags, "port", 9844, "LAN HTTPS control port (1–65535, default 9844, leading zeros are decimal)")
	device := flags.String("device", "", "output ID from devices (defaults to the current output at each session start)")
	microphoneDevice := flags.String("microphone-device", "", "explicit cable render endpoint for paired microphone/duplex sessions; use bridge-devices")
	probe := flags.Bool("probe", false, "send a quiet 440 Hz left / 660 Hz right stereo probe instead of desktop output")
	logDirectory := flags.String("log-dir", "diagnostics-private", "directory for one unique combined JSONL log per session")
	logRetention := streamNumberFlag(flags, "log-retention", 0, "keep the most recent connection logs (0 keeps all by default, maximum 10000, leading zeros are decimal)")
	legacyLog := flags.String("log", "", "removed; use --log-dir for per-session logs")
	lifetime := flags.Duration("invitation-ttl", 12*time.Hour, "connection link lifetime (1m to 23h); restart host to reset")
	noLog := flags.Bool("no-log", false, "disable automatic combined diagnostics")
	remote := flags.Bool("remote", false, "use LAN plus the imported rendezvous route; requires --paired; disables LAN discovery")
	paired := flags.Bool("paired", false, "use persistent mutually authenticated device pairing (v3)")
	noDiscovery := flags.Bool("no-discovery", false, "disable LAN discovery advertisements; requires --paired")
	pair := flags.Bool("pair", false, "open a five-minute pairing window; requires --paired")
	revokeAll := flags.Bool("revoke-all", false, "remove all approved phones before accepting connections; requires --paired (omit on later starts)")
	stateDirectory := stateDirectoryFlag(flags, "absolute protected identity directory (requires --paired)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	ip := net.ParseIP(*host)
	if *legacyLog != "" {
		fmt.Fprintln(stderr, "--log was replaced by --log-dir: each session now gets its own unique file")
		return 2
	}
	if flags.NArg() != 0 || ip == nil || ip.To4() == nil || !ip.IsPrivate() || *port < 1 || *port > 65535 {
		fmt.Fprintln(stderr, "stream requires --host <this PC's private LAN IPv4 address> and a valid --port")
		return 2
	}
	if *lifetime < time.Minute || *lifetime > 23*time.Hour || *logDirectory == "" {
		fmt.Fprintln(stderr, "Use --invitation-ttl between 1m and 23h and a nonempty --log-dir")
		return 2
	}
	if *logRetention < 0 || *logRetention > 10000 {
		fmt.Fprintln(stderr, "--log-retention must be between 0 and 10000")
		return 2
	}
	if !*paired && (*pair || *stateDirectory != "" || *noDiscovery || *revokeAll || *remote) {
		fmt.Fprintln(stderr, "--pair, --state-dir, --no-discovery, --revoke-all and --remote require --paired")
		return 2
	}
	microphoneFlag := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "microphone-device" {
			microphoneFlag = true
		}
	})
	if microphoneFlag {
		if !*paired {
			fmt.Fprintln(stderr, "--microphone-device requires --paired; microphone return uses approved phone identities")
			return 2
		}
		if err := (windowsaudio.BridgeConfig{RenderEndpointID: *microphoneDevice, Duration: time.Second}).Validate(); err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
	}
	if *paired {
		invalid := false
		flags.Visit(func(f *flag.Flag) {
			if f.Name == "invitation-ttl" {
				invalid = true
			}
		})
		if invalid {
			fmt.Fprintln(stderr, "--invitation-ttl applies only to legacy connection links; pairing windows last five minutes")
			return 2
		}
	}
	if !streamingSupported() {
		fmt.Fprintln(stderr, "WebRTC streaming requires Windows x64, Linux x64, or macOS arm64")
		return 1
	}
	// Session setup/finalization callbacks also write to the console.
	outputMu := &sync.Mutex{}
	stdout = &lockedWriter{mu: outputMu, writer: stdout}
	stderr = &lockedWriter{mu: outputMu, writer: stderr}
	streamContext, cancelStream := context.WithCancel(context.Background())
	defer cancelStream()
	var stopping atomic.Bool
	reason := "host_stopped"
	now := time.Now()
	var manager *pairing.Manager
	var pendingChanged chan struct{}
	var config *tls.Config
	var fingerprint, secret string
	var err error
	if *paired {
		var closer io.Closer
		var pending func(pairing.Pending)
		if ui != nil {
			// HTTP callbacks can arrive out of order. Wake the command loop
			// without blocking the phone or queuing obsolete request IDs.
			pendingChanged = make(chan struct{}, 1)
			pending = func(pairing.Pending) {
				select {
				case pendingChanged <- struct{}{}:
				default:
				}
			}
		}
		manager, config, closer, err = openPairedStream(ip, *stateDirectory, stdout, pending)
		if err != nil {
			fmt.Fprintln(stderr, "Cannot open protected pairing state. Check identity status and stop any other paired listener using this state directory.")
			return 1
		}
		defer closer.Close()
	} else {
		var certificate tls.Certificate
		certificate, fingerprint, err = session.Identity(ip, now)
		if err != nil {
			fmt.Fprintln(stderr, "Unable to create TLS identity")
			return 1
		}
		config = &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{certificate}}
		secret, err = session.Secret()
		if err != nil {
			fmt.Fprintln(stderr, "Unable to create invitation")
			return 1
		}
	}
	var listener net.Listener
	var remoteConfig rendezvous.RemoteConfig
	var iceCache *rendezvous.ICECache
	var formatInvitation func(string) string
	if *remote {
		remoteConfig, err = loadRemote(*stateDirectory)
		if err != nil {
			fmt.Fprintln(stderr, "Remote settings unavailable. Use remote import --config <private JSON> first.")
			return 1
		}
		iceCache = rendezvous.NewICECache(remoteConfig, nil)
		listener, err = rendezvous.Listen(streamContext, remoteConfig, nil)
		formatInvitation = remoteConfig.Invitation
		fmt.Fprintf(stdout, "Remote signaling: %s · Force TURN relay: %t\n", remoteConfig.URL, remoteConfig.ForceRelay)
	} else {
		listener, err = net.Listen("tcp4", net.JoinHostPort(*host, strconv.Itoa(*port)))
	}
	if err != nil {
		fmt.Fprintln(stderr, "Cannot listen on that address/port; use this PC's LAN address and an unused port")
		return 1
	}
	defer listener.Close()
	var localListener net.Listener
	if *remote {
		localListener, err = net.Listen("tcp4", net.JoinHostPort(*host, strconv.Itoa(*port)))
		if err != nil {
			fmt.Fprintln(stderr, "Direct LAN signaling unavailable: cannot bind the configured LAN address/port. Rendezvous remains available.")
		} else {
			defer localListener.Close()
			fmt.Fprintln(stdout, "Direct LAN signaling available at the configured host/port. Connect tries LAN first; network recovery tries rendezvous first.")
		}
	}
	expires := now.Add(*lifetime)
	var retention *diagnostics.Retention
	if !*noLog && *logRetention > 0 {
		retention = diagnostics.NewRetention(streamContext, *logDirectory, *logRetention, func(err error) {
			message := desktop.LogRetentionWarning
			fmt.Fprintln(stderr, message)
			ui.emit(desktop.Event{Kind: "message", Message: message})
		})
		defer func() {
			cancelStream()
			retention.Wait()
		}()
	}
	var control *session.Host
	makeFactory := func(microphone, duplex bool) session.Factory {
		return func(started time.Time, offer session.OfferOptions) (session.Resources, error) {
			begun := desktopSessionBegin(offer)
			ui.emit(begun)
			sessionID := begun.Session
			source := diagnostics.DesktopCapture
			if duplex {
				source = diagnostics.DuplexCapture
				if *probe {
					source = diagnostics.DuplexProbe
				}
			} else if microphone {
				source = diagnostics.PhoneMicrophone
			} else if *probe {
				source = diagnostics.StereoProbe
			}
			var recorder *diagnostics.Log
			var path string
			if !*noLog {
				recorder, path = ui.openSessionLog(*logDirectory, source, started, stderr)
				retention.Request()
			}
			fmt.Fprintln(stdout, "Session initializing.")
			if recorder != nil {
				fmt.Fprintln(stdout, "Combined session log:", path)
			}
			// Why this session could not start. Set before the factory returns;
			// End runs only after that.
			var setupErr error
			resources := session.Resources{ID: sessionID, Log: recorder, End: func(ended string, logError error, finalStatus *rtc.Status) {
				retention.Request()
				fmt.Fprintln(stdout, "Session ended:", ended)
				for _, event := range desktopSessionEnd(sessionID, ended, setupErr, finalStatus) {
					ui.emit(event)
				}
				if ended == "session_initialization_failed" && setupErr != nil {
					fmt.Fprintln(stderr, "Session could not start:", setupErr)
				}
				if ended == "offer_failed" && finalStatus != nil && finalStatus.ICEGathering != nil {
					g := finalStatus.ICEGathering
					fmt.Fprintf(stderr, "ICE gathering: %s; relay candidates: %d; elapsed: %d ms.\n", g.Result, g.RelayCandidates, g.ElapsedMS)
				}
				if ended == "microphone_bridge_failed" {
					if finalStatus != nil && finalStatus.BridgeErrorOperation != "" {
						fmt.Fprintf(stderr, "Microphone bridge failed: %s (HRESULT 0x%08X).\n", finalStatus.BridgeErrorOperation, uint32(finalStatus.BridgeErrorHRESULT))
					} else {
						fmt.Fprintln(stderr, "Microphone bridge failed; native failure details are unavailable.")
					}
					fmt.Fprintln(stderr, "If the cable endpoint changed, refresh the --microphone-device render ID with bridge-devices.")
				}
				reportSessionLog(path, ended, recorder.Incomplete(), logError, stdout, stderr)
				// A session can finish while the entire host is stopping. Expiry
				// closes the session inside Check, before the main loop returns.
				if !stopping.Load() && streamContext.Err() == nil && (*paired || time.Now().Before(expires)) {
					if *paired {
						fmt.Fprintln(stdout, "Waiting for a paired phone to reconnect.")
					} else {
						fmt.Fprintln(stdout, "Waiting for another connection with the same link (until host shutdown or link expiry).")
					}
				}
			}, LogWarning: func() {
				ui.sessionLogIncomplete(stderr)
			}}
			var peer rtc.Peer
			var openErr error
			// CLI quit, listener failure and link expiry can close the host
			// without canceling the caller's context.
			if control.Closing() {
				return resources, session.ErrHostStopping
			}
			capture, deviceErr := sessionCaptureDevice(ctx, source, desktop.Settings{
				CaptureDevice: *device, MicrophoneDevice: *microphoneDevice,
			}, ui, desktopAudioDevices)
			// The host loop may not have reached Close yet. Don't report an
			// interrupted setup as a device failure to the returning phone.
			if ctx.Err() != nil || control.Closing() {
				return resources, session.ErrHostStopping
			}
			if deviceErr != nil {
				setupErr = deviceErr
				return resources, deviceErr
			}
			peerOptions := rtc.Options{EnableRenomination: iceCache != nil, ContinuousICE: iceCache != nil && offer.ContinuousICE}
			if duplex {
				fmt.Fprintln(stdout, "Duplex session. Desktop audio and phone microphone share this connection; cable output starts muted.")
				peer, openErr = rtc.OpenDuplex(capture, *microphoneDevice, *probe, peerOptions)
			} else if microphone {
				fmt.Fprintln(stdout, "Phone microphone session. Desktop loopback capture is off; cable output starts muted.")
				peer, openErr = rtc.OpenMicrophone(*microphoneDevice, peerOptions)
			} else {
				peer, openErr = rtc.Open(capture, *probe, peerOptions)
			}
			if openErr == nil && iceCache != nil {
				openErr = rtc.SetICEProvider(peer, remoteICEProvider(remoteConfig.ForceRelay, func() (rendezvous.ICEConfiguration, error) {
					return iceCache.Get(ctx)
				}))
			}
			resources.Peer = peer
			setupErr = openErr
			return resources, openErr
		}
	}
	factory := makeFactory(false, false)
	if *paired {
		control, err = session.NewPairedHost(manager, factory)
		if err != nil {
			fmt.Fprintln(stderr, "Cannot initialize paired listener")
			return 1
		}
	} else {
		control = session.NewHost(secret, expires, factory)
	}
	if microphoneFlag {
		control.EnableMicrophoneReturn(makeFactory(true, false))
		control.EnableDuplex(makeFactory(true, true))
	}
	if *revokeAll {
		// Argument checks, the exclusive protected-state lock and listener bind
		// have succeeded. Clear approvals before serving HTTP or opening --pair.
		if err := revokeAllPairings(manager, control, stdout); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}
	if ui != nil {
		var allowed map[string]bool
		if manager != nil {
			devices := manager.Devices()
			allowed = make(map[string]bool, len(devices))
			for _, dev := range devices {
				allowed[dev.Fingerprint] = true
			}
		}
		for key, audio := range ui.DeviceAudio {
			if allowed != nil && !allowed[key] {
				continue
			}
			_ = control.SetHostAudioMute(key, audio.Muted, audio.Deafened)
		}
	}
	server := streamServer(control, config, !*remote)
	servers := []*http.Server{server}
	done := make(chan error, 1)
	serve := func(server *http.Server, listener net.Listener, required bool) {
		go func() {
			err := server.Serve(tls.NewListener(listener, server.TLSConfig))
			if required {
				done <- err
				return
			}
			if !stopping.Load() && ctx.Err() == nil {
				fmt.Fprintln(stderr, "Direct LAN signaling stopped; remote rendezvous remains available.")
			}
		}()
	}
	serve(server, listener, true)
	if localListener != nil {
		localServer := streamServer(control, config, true)
		servers = append(servers, localServer)
		serve(localServer, localListener, false)
	}
	type watchdogUpdate struct {
		status session.SessionStatus
		phone  *session.PhoneStatus
	}
	watchdogCh := make(chan watchdogUpdate, session.MaxConcurrentSessions*2)
	stopWatchdog := make(chan struct{})
	var stopWatchdogOnce sync.Once
	closeWatchdog := func() {
		stopWatchdogOnce.Do(func() { close(stopWatchdog) })
	}
	var advertisement *discovery.Advertisement
	var discoveryWarning string
	var deviceCommands *deviceCommandDispatcher
	defer func() {
		stopping.Store(true)
		closeWatchdog()
		if deviceCommands != nil {
			deviceCommands.StopAccepting()
		}
		shutdownStreams(servers, func() {
			control.Close(reason)
			advertisement.Close()
		})
		cancelStream()
		if deviceCommands != nil {
			deviceCommands.Wait()
		}
		retention.Wait()
		fmt.Fprintln(stdout, "Stopped.")
	}()
	var commands <-chan string
	if *paired {
		if !*noDiscovery && !*remote {
			advertisement, discoveryWarning = ui.startDiscovery(ip, *port, manager.HostKey(), discovery.Start)
			if advertisement != nil {
				fmt.Fprintln(stdout, "LAN discovery:", advertisement.Name, "(Phone: Find computer on Wi-Fi).")
			} else if ui == nil {
				fmt.Fprintln(stderr, discoveryWarning)
			}
		} else {
			fmt.Fprintln(stdout, "LAN discovery disabled. QR/manual connections remain available.")
		}
		fmt.Fprintln(stdout, "Paired playback ready. Stop ends the current stream. Approved phones stay paired when the host restarts.")
		if microphoneFlag {
			fmt.Fprintln(stdout, "On an approved phone, turn on Send microphone before connecting. For two-way audio, also turn on Play desktop audio.")
		} else {
			fmt.Fprintln(stdout, "For playback, turn on Play desktop audio and leave Send microphone off. This host started without --microphone-device.")
		}
		fmt.Fprintln(stdout, pairingHelp)
		if *pair {
			if err := printPairing(manager, ip.String(), *port, stdout, formatInvitation); err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
		}
		if ui == nil {
			commands = pairingCommands(ctx, os.Stdin)
		}
	} else {
		invitation := session.Invitation{Host: ip.String(), Port: *port, Fingerprint: fingerprint, Token: secret, ExpiresAt: expires.Unix()}
		fmt.Fprintln(stdout, "Paste this private, reusable connection link into MicDrop on your phone and tap Connect.")
		fmt.Fprintln(stdout, invitation.String())
		fmt.Fprintln(stdout, "Connection link expires:", expires.Format(time.RFC3339))
		fmt.Fprintln(stdout, "Stop ends the current stream. Tap Reconnect on your phone to start another. Ctrl+C stops the host and revokes this link.")
	}
	fmt.Fprintln(stdout, "Waiting for a connection. No capture or session log is opened while idle.")
	var desktopCommands <-chan desktop.Command
	if ui != nil {
		desktopCommands = ui.Commands
		deviceCommands = newDeviceCommandDispatcher(func(cmd desktop.Command) {
			if !stopping.Load() && ctx.Err() == nil {
				ui.command(cmd, manager, control, ip.String(), *port, formatInvitation)
			}
		})
		message := i18n.Tf("connection.lan_control", "addr", net.JoinHostPort(*host, strconv.Itoa(*port)))
		replaceOnStop := true
		if discoveryWarning != "" {
			message += " · " + discoveryWarning
		}
		if *remote {
			message += " · " + i18n.T("connection.remote_configured")
			if localListener == nil {
				message = i18n.T("connection.lan_listener_unavailable_remote")
				replaceOnStop = false
			}
		}
		ui.emit(desktop.Event{Kind: "ready", Message: message, ReplaceOnStop: replaceOnStop})
		ui.phones(manager)
	}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-pendingChanged:
			// Read and publish on the same loop as pair, approve and reject.
			if p, ok := manager.Pending(); ok {
				ui.emit(desktop.Event{Kind: "pending", Pending: desktop.Pending{ID: p.ID, Name: p.Label, Key: p.Fingerprint}})
			}
		case command, ok := <-desktopCommands:
			if !ok {
				desktopCommands = nil
				continue
			}
			if !stopping.Load() && ctx.Err() == nil {
				ui.dispatchCommand(command, deviceCommands, manager, control, ip.String(), *port, formatInvitation)
			}
		case line, ok := <-commands:
			if !ok {
				commands = nil
				if !stopping.Load() && ctx.Err() == nil {
					fmt.Fprintln(stdout, "Console input closed; local approval commands are unavailable.")
				}
				continue
			}
			if pairingCommand(line, manager, control, ip.String(), *port, stdout, stderr, formatInvitation) {
				return 0
			}
		case <-ctx.Done():
			return 0
		case <-done:
			if ctx.Err() != nil {
				return 0
			}
			reason = "listener_stopped"
			fmt.Fprintln(stderr, "Control listener stopped")
			return 1
		case <-ticker.C:
			if !*paired && !time.Now().Before(expires) {
				closeWatchdog()
			}
			checkErr := control.StartChecks(ui != nil, func(entry session.SessionStatus, phone *session.PhoneStatus) {
				if stopping.Load() {
					return
				}
				select {
				case watchdogCh <- watchdogUpdate{status: entry, phone: phone}:
				case <-stopWatchdog:
				default:
					// The stream loop is behind. Drop this sample so the
					// watchdog goroutine can finish; the next tick sends a
					// newer status if the session is still active.
				}
			})
			if checkErr != nil {
				reason = "connection_link_expired"
				fmt.Fprintln(stdout, checkErr)
				return 0
			}
		case update := <-watchdogCh:
			entry := update.status
			status := entry.Status
			ui.emit(desktopSessionStatus(entry))
			if update.phone != nil {
				row := desktopPhoneState(update.phone, &status)
				ui.emit(desktop.Event{Kind: "phone_state", Session: entry.Session, PhoneKey: entry.Client, Connection: &row})
			}
			if !*paired {
				_ = writeJSON(stdout, &status)
			}
		}
	}
}

func streamServer(control http.Handler, config *tls.Config, local bool) *http.Server {
	if local {
		control = session.LocalSignaling(control)
	}
	return &http.Server{Handler: control, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 40 * time.Second, IdleTimeout: 20 * time.Second, MaxHeaderBytes: 4096,
		ErrorLog: log.New(io.Discard, "", 0), TLSConfig: config}
}

func shutdownStreams(servers []*http.Server, stopMedia func()) {
	// Stop capture first, then allow an in-flight Stop acknowledgment to flush.
	// Closing the listener/connections immediately can turn an intentional Stop
	// into an unconfirmed one even after the handler accepted it.
	stopMedia()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var finished sync.WaitGroup
	for _, server := range servers {
		finished.Add(1)
		go func() {
			defer finished.Done()
			_ = server.Shutdown(ctx)
			_ = server.Close() // Bound cleanup even if a handler fails to finish.
		}()
	}
	finished.Wait()
}

// Both streams share the lock in case stdout and stderr use the same writer.
type lockedWriter struct {
	mu     *sync.Mutex
	writer io.Writer
}

func (w *lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.writer.Write(p)
}
