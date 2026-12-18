package main

import (
	"flag"
	"os"

	"github.com/novalct-linux/novalct/internal/cli"
	"github.com/novalct-linux/novalct/internal/gui"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		os.Exit(gui.Run(gui.LaunchOptions{}))
	}

	if args[0] == "gui" {
		fs := flag.NewFlagSet("gui", flag.ExitOnError)
		target := fs.String("target", "", "Initial controller URI (e.g. serial:///dev/ttyUSB0, demo://msd300)")
		demo := fs.Bool("demo", false, "Auto-select built-in MSD300 simulator")
		autoConnect := fs.Bool("connect", false, "Connect automatically on startup")
		lang := fs.String("lang", "", "UI language override: ru or en")
		_ = fs.Parse(args[1:])

		opts := gui.LaunchOptions{
			InitialTarget: *target,
			AutoConnect:   *autoConnect,
			Lang:          *lang,
		}
		if *demo {
			opts.InitialTarget = "demo://msd300"
			opts.AutoConnect = true
		}
		os.Exit(gui.Run(opts))
	}

	if args[0] == "testtool" {
		fs := flag.NewFlagSet("testtool", flag.ExitOnError)
		fullscreen := fs.Bool("fullscreen", false, "Open TestTool in native fullscreen mode")
		pattern := fs.String("pattern", "grid", "Initial pattern: grid|bars|red|green|blue|white|black|gray|hlines|vlines|diag|aging|custom")
		cabW := fs.Int("cab-w", 256, "Cabinet width in pixels for grid pattern")
		cabH := fs.Int("cab-h", 256, "Cabinet height in pixels for grid pattern")
		graySteps := fs.Int("gray-steps", 32, "Grayscale ramp steps (8..256)")
		lang := fs.String("lang", "", "UI language override: ru or en")
		_ = fs.Parse(args[1:])

		os.Exit(gui.RunTestTool(gui.TestToolOptions{
			Fullscreen: *fullscreen,
			Pattern:    *pattern,
			CabWidth:   *cabW,
			CabHeight:  *cabH,
			GraySteps:  *graySteps,
			Lang:       *lang,
		}))
	}

	os.Exit(cli.Run(args))
}
