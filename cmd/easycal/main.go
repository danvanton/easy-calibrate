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
	"time"

	"github.com/danvanton/easy-calibrate/internal/meter"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/server"
	"github.com/danvanton/easy-calibrate/internal/session"
	"github.com/danvanton/easy-calibrate/web"
)

var version = "dev"

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "patterns":
			os.Exit(cmdPatterns(os.Args[2:]))
		case "read":
			os.Exit(cmdRead(os.Args[2:]))
		case "version", "--version", "-version":
			fmt.Println("easycal", version)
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
	srv := server.New(server.Config{SessionDir: *dir, Spotread: sr, FFmpeg: *ffmpeg, Version: version}, web.Files())
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Printf("cannot listen on %s: %v", *addr, err)
		return 1
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	local := "http://127.0.0.1:" + port + "/"
	fmt.Printf("Easy Calibrate %s is running at %s\n", version, local)
	if *lan {
		for _, ip := range lanIPs() {
			fmt.Printf("On your phone, open http://%s:%s/\n", ip, port)
		}
	}
	fmt.Println("Sessions are saved in", *dir)
	fmt.Println("Press Ctrl+C to quit.")
	if !*noBrowser {
		openBrowser(local)
	}

	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = hs.Shutdown(sctx)
	}()
	if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Print(err)
		return 1
	}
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
