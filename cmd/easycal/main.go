// Command easycal is the Easy Calibrate controller: a small web server that
// drives the meter and walks you through calibrating your TV, step by step.
//
//	easycal                 start the app and open it in your browser
//	easycal patterns ...    make pattern files for a USB stick, without the UI
//	easycal read            take one meter reading (to check the meter works)
//	easycal version
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/danvanton/easy-calibrate/internal/meter"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/server"
	"github.com/danvanton/easy-calibrate/internal/session"
	"github.com/danvanton/easy-calibrate/web"
)

var version = "dev"

func main() {
	if len(os.Args) == 1 && detachFromApp() {
		return
	}
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "patterns":
			os.Exit(cmdPatterns(os.Args[2:]))
		case "read":
			os.Exit(cmdRead(os.Args[2:]))
		case "version", "--version", "-version":
			fmt.Println("easycal", version)
			fmt.Println("Copyright (C) 2026 danvanton. Free software under the GNU AGPL, version 3 or later, with no warranty.")
			fmt.Println("Source code: https://github.com/danvanton/easy-calibrate")
			return
		case "serve":
			os.Args = append(os.Args[:1], os.Args[2:]...)
		}
	}
	os.Exit(cmdServe(os.Args[1:]))
}

// spotreadFlags registers the meter flags; call the returned function after
// parsing to get the configuration.
func spotreadFlags(fs *flag.FlagSet) func() meter.SpotreadConfig {
	c := meter.SpotreadConfig{}
	fs.StringVar(&c.Path, "spotread", "", "path to ArgyllCMS spotread (searched for if empty)")
	fs.StringVar(&c.DisplayType, "display-type", "", "spotread -y display type, e.g. l or e (meter default if empty)")
	fs.StringVar(&c.Correction, "correction", "", "colorimeter correction file (.ccss or .ccmx) for spotread -X")
	mode := fs.String("meter-mode", string(meter.DefaultMode()), "how to drive spotread: session (one long-running process) or oneshot")
	fs.DurationVar(&c.Timeout, "read-timeout", 90*time.Second, "time limit for one reading")
	return func() meter.SpotreadConfig {
		c.Mode = meter.Mode(*mode)
		return c
	}
}

func cmdServe(args []string) int {
	fs := flag.NewFlagSet("easycal", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8642", "address to listen on")
	lan := fs.Bool("lan", false, "listen on your home network too, so a phone at the TV can open the app")
	noBrowser := fs.Bool("no-browser", false, "don't open the browser")
	dir := fs.String("sessions", session.DefaultDir(), "folder where sessions are saved")
	ffmpeg := fs.String("ffmpeg", "", "path to ffmpeg (searched for if empty)")
	srFlags := spotreadFlags(fs)
	_ = fs.Parse(args)
	sr := srFlags()

	if *lan && strings.HasPrefix(*addr, "127.0.0.1:") {
		*addr = "0.0.0.0" + strings.TrimPrefix(*addr, "127.0.0.1")
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		// Opened twice: show the copy that is already running.
		if _, port, _ := net.SplitHostPort(*addr); server.Running("127.0.0.1:" + port) {
			local := "http://127.0.0.1:" + port + "/"
			fmt.Println("Easy Calibrate is already running at", local)
			if !*noBrowser {
				openBrowser(local)
			}
			return 0
		}
		addrSet := false
		fs.Visit(func(f *flag.Flag) { addrSet = addrSet || f.Name == "addr" })
		if !addrSet {
			// Another program has the usual port: any free one will do.
			host, _, _ := net.SplitHostPort(*addr)
			ln, err = net.Listen("tcp", net.JoinHostPort(host, "0"))
		}
		if err != nil {
			log.Printf("cannot listen on %s: %v", *addr, err)
			pauseIfOwnWindow()
			return 1
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv := server.New(server.Config{SessionDir: *dir, Spotread: sr, FFmpeg: *ffmpeg, Version: version, Quit: stop}, web.Files())
	defer srv.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	local := "http://127.0.0.1:" + port + "/"
	fmt.Printf("Easy Calibrate %s is running at %s\n", version, local)
	if *lan {
		for _, ip := range lanIPs() {
			fmt.Printf("On your phone, open http://%s:%s/\n", ip, port)
		}
	}
	fmt.Println("Sessions are saved in", *dir)
	fmt.Println("Keep this window open while you calibrate. To quit, press Quit in the app, or Ctrl+C here.")
	if !*noBrowser {
		openBrowser(local)
	}

	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	shut := make(chan struct{})
	go func() {
		defer close(shut)
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if hs.Shutdown(sctx) != nil {
			_ = hs.Close() // stops a meter reading in progress
		}
	}()
	if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Print(err)
		pauseIfOwnWindow()
		return 1
	}
	<-shut // let the last responses, such as the one to Quit, go out
	return 0
}

func cmdPatterns(args []string) int {
	fs := flag.NewFlagSet("easycal patterns", flag.ExitOnError)
	out := fs.String("out", "EasyCalibrate patterns", "output folder (copy it to a USB stick)")
	format := fs.String("format", "hdr10", "sdr or hdr10")
	step := fs.Float64("step", 10, "gray step in percent (10 or 5)")
	color := fs.Bool("color", true, "also make the color patterns")
	window := fs.Float64("window", 10, "window size in percent of the screen area (100 = full field)")
	minutes := fs.Float64("minutes", 10, "length of each file in minutes")
	size := fs.String("size", "3840x2160", "resolution")
	maxDML := fs.Int("max-dml", 1000, "HDR10 mastering display peak, nits")
	maxCLL := fs.Int("max-cll", 1000, "HDR10 MaxCLL")
	maxFALL := fs.Int("max-fall", 400, "HDR10 MaxFALL")
	ffmpeg := fs.String("ffmpeg", "", "path to ffmpeg")
	_ = fs.Parse(args)
	f, err := patterns.ParseFormat(*format)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	var w, h int
	if _, err := fmt.Sscanf(*size, "%dx%d", &w, &h); err != nil {
		fmt.Fprintln(os.Stderr, "bad -size:", *size)
		return 2
	}
	o := patterns.Options{Format: f, Step: *step, Color: *color, Width: w, Height: h, Window: *window / 100,
		Duration: time.Duration(*minutes * float64(time.Minute)), OutDir: *out, FFmpeg: *ffmpeg,
		MaxDML: *maxDML, MaxCLL: *maxCLL, MaxFALL: *maxFALL, Verify: true}
	_, err = patterns.Generate(context.Background(), o, func(p patterns.Progress) {
		fmt.Printf("[%d/%d] %s\n", p.Done, p.Total, p.File)
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	fmt.Println("Done. Copy the folder to a USB stick:", *out)
	return 0
}

func cmdRead(args []string) int {
	fs := flag.NewFlagSet("easycal read", flag.ExitOnError)
	n := fs.Int("n", 1, "number of readings")
	srFlags := spotreadFlags(fs)
	_ = fs.Parse(args)
	sr := srFlags()
	m, err := meter.NewSpotread(sr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer m.Close()
	fmt.Println("Using", m.Describe())
	for i := 0; i < *n; i++ {
		r, err := m.Read(context.Background())
		if err != nil {
			fmt.Fprintln(os.Stderr, "reading failed:", err)
			return 1
		}
		x, y := r.XYZ.Chromaticity()
		fmt.Printf("Y %.4f nits  x %.4f  y %.4f   (%s)\n", r.XYZ.Y, x, y, r.Raw)
	}
	return 0
}

func lanIPs() []string {
	var out []string
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && !ipn.IP.IsLoopback() && ipn.IP.IsPrivate() {
			out = append(out, ipn.IP.String())
		}
	}
	return out
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
