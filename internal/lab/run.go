// Package lab contains only local measurements and the offline demonstration.
package lab

import sdk "github.com/zamadshakil/kite-p2p"

// Run dispatches CLI commands. No lab imports are needed to use the SDK.
func Run(args []string) error {
	if len(args) == 0 || args[0] == "demo" {
		return demo()
	}
	if len(args) == 2 {
		switch args[0] {
		case "channels":
			return measurePolicies(args[1], []string{kite, channels}, "channels.csv")
		case "controls":
			return controls(args[1])
		case "study":
			return study(args[1])
		case "bench":
			return benchmark(args[1])
		case "sweep":
			return sweep(args[1])
		}
	}
	return sdk.RunPeer(args)
}
