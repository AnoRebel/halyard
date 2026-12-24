package shell

import (
	"fmt"
	"strings"
	"time"

	"github.com/AnoRebel/halyard/apps/desktop/internal/notify"
)

// Actions a tray item can trigger. Routes are what the window navigates to.
const (
	ActToggle    = "toggle"
	ActOpen      = "open:" // + session ID
	ActPauseAll  = "pause-all"
	ActResumeAll = "resume-all"
	ActSendFiles = "route:/?panel=send&focus=files" // the start page brings the panel forward
	ActSendText  = "route:/?panel=send&focus=text"
	ActReceive   = "route:/?panel=receive"
	ActMuteHour  = "mute:1h"
	ActMuteDay   = "mute:tomorrow"
	ActUnmute    = "unmute"
	ActHide      = "hide"     // hide from devices that aren't paired
	ActUnhide    = "unhide"   // stop hiding
	ActShowFor   = "show:10m" // a hidden device: visible for 10 minutes
	ActShowOff   = "show:off" // end that early
	ActUpdates   = "updates"  // open Settings → Updates and look now
	ActAbout     = "about"
	ActQuit      = "quit"
)

// Transfer is a running or paused transfer as the tray shows it.
type Transfer struct {
	ID      string
	Label   string // "report.pdf → laptop"
	Percent int    // 0–100, or -1 when the size is unknown
	Paused  bool
	Waiting bool    // a recipient has no path right now; retried
	Queued  bool    // waits for its turn
	Speed   float64 // bytes per second, 0 until measured
	ETA     int64   // seconds left, 0 when unknown

	Receiving bool // can't be paused here, only by the sender
}

// MenuState is everything the menu depends on.
type MenuState struct {
	Shown      bool
	Transfers  []Transfer
	MutedUntil time.Time
	Visibility Visibility
	Now        time.Time
	Clock      string // Clock12 or Clock24 (anything else: 24-hour)
}

// Visibility is what the tray shows of engine.Visibility; Known is false
// until the engine answered (no item then).
type Visibility struct {
	Known, Hidden, Visible bool
	Until                  time.Time
}

// Item is one menu entry; a zero Label is a separator.
type Item struct {
	Label   string
	Action  string
	Enabled bool
	Sub     []Item
}

var sep = Item{}

// maxTransfers listed; the rest are summed up in one line. A tray menu
// someone has to read is one they stop using.
const maxTransfers = 5

// BuildMenu lays out the tray menu for st.
func BuildMenu(st MenuState) []Item {
	toggle := "Show Halyard"
	if st.Shown {
		toggle = "Hide Halyard"
	}
	m := []Item{{Label: toggle, Action: ActToggle, Enabled: true}}

	if len(st.Transfers) > 0 {
		m = append(m, sep)
		running, paused := 0, 0
		for i, t := range st.Transfers {
			switch {
			case t.Receiving:
			case t.Paused:
				paused++
			default:
				running++
			}
			if i < maxTransfers {
				m = append(m, Item{Label: transferLine(t), Action: ActOpen + t.ID, Enabled: true})
			}
		}
		if n := len(st.Transfers) - maxTransfers; n > 0 {
			m = append(m, Item{Label: fmt.Sprintf("and %d more…", n), Action: ActToggle, Enabled: true})
		}
		m = append(m,
			Item{Label: "Pause all", Action: ActPauseAll, Enabled: running > 0},
			Item{Label: "Resume all", Action: ActResumeAll, Enabled: paused > 0})
	}

	m = append(m, sep,
		Item{Label: "Send files…", Action: ActSendFiles, Enabled: true},
		Item{Label: "Send text…", Action: ActSendText, Enabled: true},
		Item{Label: "Receive…", Action: ActReceive, Enabled: true},
		sep)
	if st.Now.Before(st.MutedUntil) {
		m = append(m, Item{Label: "Turn notifications back on (off until " + until(st.Now, st.MutedUntil, st.Clock) + ")", Action: ActUnmute, Enabled: true})
	} else {
		m = append(m, Item{Label: "Do not disturb", Enabled: true, Sub: []Item{
			{Label: "For 1 hour", Action: ActMuteHour, Enabled: true},
			{Label: "Until tomorrow", Action: ActMuteDay, Enabled: true},
		}})
	}
	if v := st.Visibility; v.Known {
		switch {
		case !v.Hidden:
			m = append(m, Item{Label: "Visible on my networks", Enabled: true, Sub: []Item{
				{Label: "Hide from devices that aren't paired", Action: ActHide, Enabled: true},
			}})
		case v.Visible:
			m = append(m, Item{Label: "Visible until " + until(st.Now, v.Until, st.Clock), Enabled: true, Sub: []Item{
				{Label: "Hide again now", Action: ActShowOff, Enabled: true},
				{Label: "Stop hiding", Action: ActUnhide, Enabled: true},
			}})
		default:
			m = append(m, Item{Label: "Hidden from devices that aren't paired", Enabled: true, Sub: []Item{
				{Label: "Visible for 10 minutes", Action: ActShowFor, Enabled: true},
				{Label: "Stop hiding", Action: ActUnhide, Enabled: true},
			}})
		}
	}
	return append(m, sep,
		Item{Label: "Check for updates…", Action: ActUpdates, Enabled: true},
		Item{Label: "About Halyard", Action: ActAbout, Enabled: true},
		sep,
		Item{Label: "Quit Halyard", Action: ActQuit, Enabled: true})
}

// literal keeps a menu from taking _ (Linux) or & (Windows) in a file or
// device name for the mark of a keyboard shortcut, and leaving it out.
func literal(goos, label string) string {
	switch goos {
	case "linux":
		return strings.ReplaceAll(label, "_", "__")
	case "windows":
		return strings.ReplaceAll(label, "&", "&&")
	}
	return label
}

func transferLine(t Transfer) string {
	switch {
	case t.Paused:
		return t.Label + " · paused"
	case t.Queued:
		return t.Label + " · waiting for its turn"
	case t.Waiting:
		return t.Label + " · waiting for the other device"
	case t.Percent >= 0:
		s := fmt.Sprintf("%s · %d%%", t.Label, t.Percent)
		if t.Speed > 0 {
			s += fmt.Sprintf(", %s/s", notify.Size(int64(t.Speed)))
		}
		if t.ETA > 0 {
			s += ", " + (time.Duration(t.ETA) * time.Second).String() + " left"
		}
		return s
	}
	return t.Label
}

func until(now, t time.Time, clock string) string {
	layout := "15:04"
	if clock == Clock12 {
		layout = "3:04 PM"
	}
	if t.YearDay() != now.YearDay() || t.Year() != now.Year() {
		layout = "Mon " + layout
	}
	return t.Format(layout)
}

// Tooltip is the tray's hover text, the one live surface every platform
// has. The label is never changed after start: on Linux it is the tray's
// D-Bus Id (panels find the icon by it), and writing it while the tray is
// starting can crash inside godbus. On Linux the panel shows the label
// ("Halyard") as the title, so the tooltip is only the line under it.
func Tooltip(goos string, ts []Transfer) string {
	var running []string
	for _, t := range ts {
		if !t.Paused {
			running = append(running, transferLine(t))
		}
	}
	line := "Private file transfers"
	switch len(running) {
	case 0:
	case 1:
		line = running[0]
	default:
		line = fmt.Sprintf("%d transfers: %s", len(running), strings.Join(running[:2], "; "))
	}
	if goos == "linux" {
		return line
	}
	if len(running) == 0 {
		return "Halyard"
	}
	return "Halyard: " + line
}
