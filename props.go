package main

import (
	"errors"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Props edits server.properties and keeps its comments and order.
type Props struct {
	path  string
	lines []string
}

func loadProps(path string) (*Props, error) {
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	return &Props{path, strings.Split(strings.TrimRight(s, "\n"), "\n")}, nil
}

func split(line string) (k, v string, ok bool) {
	t := strings.TrimSpace(line)
	if t == "" || t[0] == '#' {
		return
	}
	k, v, ok = strings.Cut(t, "=")
	return strings.TrimSpace(k), strings.TrimSpace(v), ok
}

func (p *Props) Get(key string) (string, bool) {
	for i := len(p.lines) - 1; i >= 0; i-- {
		if k, v, ok := split(p.lines[i]); ok && k == key {
			return v, true
		}
	}
	return "", false
}

func (p *Props) Value(key string) string {
	if v, ok := p.Get(key); ok {
		return v
	}
	for _, f := range fields {
		if f.Key == key {
			return f.Default
		}
	}
	return ""
}

func (p *Props) Set(key, val string) {
	val = strings.NewReplacer("\n", " ", "\r", " ").Replace(val)
	done := false
	for i, l := range p.lines {
		if k, _, ok := split(l); ok && k == key {
			p.lines[i], done = key+"="+val, true
		}
	}
	if done {
		return
	}
	off := regexp.MustCompile(`^#\s*` + regexp.QuoteMeta(key) + `=`)
	for i, l := range p.lines {
		if off.MatchString(l) {
			p.lines[i] = key + "=" + val
			return
		}
	}
	p.lines = append(p.lines, key+"="+val)
}

func (p *Props) Save() error {
	return writeFile(p.path, []byte(strings.Join(p.lines, "\n")+"\n"))
}

func (p *Props) text() string { return strings.Join(p.lines, "\n") }

// Extra lists options in the file that this version of World Builder has no form for,
// with the explanation Mojang put next to them.
func (p *Props) Extra() []Field {
	known := map[string]bool{}
	for _, f := range fields {
		known[f.Key] = true
	}
	out := []Field{}
	for i, l := range p.lines {
		k, v, ok := split(l)
		if !ok || known[k] {
			continue
		}
		var help []string
		for j := i + 1; j < len(p.lines) && strings.HasPrefix(strings.TrimSpace(p.lines[j]), "#"); j++ {
			help = append(help, strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(p.lines[j]), "#")))
		}
		f := Field{Key: k, Label: k, Help: strings.Join(help, " "), Type: "text", Default: v, Group: "expert"}
		if v == "true" || v == "false" {
			f.Type = "bool"
		}
		out = append(out, f)
	}
	return out
}

type Field struct {
	Key     string      `json:"key"`
	Label   string      `json:"label"`
	Help    string      `json:"help"`
	Type    string      `json:"type"` // bool, choice, int, float, text
	Options [][2]string `json:"options,omitempty"`
	Min     int         `json:"min"`
	Max     int         `json:"max"`
	Default string      `json:"default"`
	Group   string      `json:"group"`
}

func yes(k, label, help, def, group string) Field {
	return Field{Key: k, Label: label, Help: help, Type: "bool", Default: def, Group: group}
}
func pick(k, label, help, def, group string, o ...string) Field {
	f := Field{Key: k, Label: label, Help: help, Type: "choice", Default: def, Group: group}
	for i := 0; i+1 < len(o); i += 2 {
		f.Options = append(f.Options, [2]string{o[i], o[i+1]})
	}
	return f
}
func whole(k, label, help, def, group string, lo, hi int) Field {
	return Field{Key: k, Label: label, Help: help, Type: "int", Min: lo, Max: hi, Default: def, Group: group}
}
func words(k, label, help, def, group, typ string) Field {
	return Field{Key: k, Label: label, Help: help, Type: typ, Default: def, Group: group}
}

var onOff = []string{"disabled", "Off", "observe", "Watch only", "enforce", "On"}

// Every option Bedrock Dedicated Server understands, in plain words.
var fields = []Field{
	pick("gamemode", "Game mode", "How new players play.", "survival", "game", "survival", "Survival", "creative", "Creative", "adventure", "Adventure"),
	yes("force-gamemode", "Same mode for everyone", "Puts players back in the game mode above, even if they had another one.", "false", "game"),
	pick("difficulty", "Difficulty", "Peaceful has no monsters. Hard has the toughest ones.", "easy", "game", "peaceful", "Peaceful", "easy", "Easy", "normal", "Normal", "hard", "Hard"),
	yes("allow-cheats", "Cheats", "Lets helpers type commands in the game. Turning this on switches off achievements in this world.", "false", "game"),
	yes("texturepack-required", "Must use this server's textures", "Players have to accept the server's resource packs to join.", "false", "game"),
	yes("disable-client-vibrant-visuals", "Turn off Vibrant Visuals", "Players see the normal graphics here.", "false", "game"),

	whole("max-players", "Most players at once", "More players need a faster computer.", "10", "players", 1, 200),
	yes("allow-list", "Invite only", "Only people on your invite list can join. Safest choice.", "true", "players"),
	yes("online-mode", "Check who players are", "Players must be signed in to a Microsoft account. Keep this on, or people can pretend to be someone else.", "true", "players"),
	pick("default-player-permission-level", "New players can", "What someone may do the first time they join.", "member", "players", "visitor", "Only look around", "member", "Build and play", "operator", "Do everything (helper)"),
	pick("chat-restriction", "Chat", "Whether players can write messages.", "None", "players", "None", "On", "Dropped", "Messages are not sent", "Disabled", "Hidden, except for helpers"),
	whole("player-idle-timeout", "Send away sleepy players after (minutes)", "Players who don't move for this long are disconnected. 0 means never.", "30", "players", 0, 10000),
	yes("disable-custom-skins", "Block home-made skins", "Only skins from the Marketplace or the game are shown.", "false", "players"),
	yes("disable-player-interaction", "Ignore other players", "Tells games to ignore other players when touching or hitting things.", "false", "players"),
	yes("allow-player-joining", "Doors open", "When off, nobody can join unless an add-on lets them in.", "true", "players"),

	whole("view-distance", "How far you can see (chunks)", "Lower this first if the server feels slow.", "32", "speed", 5, 96),
	whole("tick-distance", "How far things keep moving (chunks)", "Animals, crops and machines work this far from each player.", "4", "speed", 4, 12),
	whole("max-threads", "Computer power", "How many processor threads the server may use. 0 means as many as it can.", "8", "speed", 0, 256),
	yes("client-side-chunk-generation-enabled", "Let players' devices help draw far away", "Less work for the server.", "true", "speed"),
	words("server-build-radius-ratio", "Share of the view the server builds", "\"Disabled\" lets the server decide, or a number from 0.0 to 1.0.", "Disabled", "speed", "text"),
	whole("compression-threshold", "Compress messages bigger than (bytes)", "1 compresses almost everything.", "1", "speed", 0, 65535),
	pick("compression-algorithm", "Compression type", "zlib is smaller. snappy is faster.", "zlib", "speed", "zlib", "zlib", "snappy", "snappy"),
	words("persistent-ticking-area-max-count", "Most always-on areas", "A number, or \"unlimited\".", "10", "speed", "text"),
	words("persistent-ticking-area-max-chunks", "Largest always-on area (chunks)", "A number, or \"unlimited\".", "100", "speed", "text"),
	words("transient-ticking-area-max-chunks", "Largest temporary area per add-on (chunks)", "A number, or \"unlimited\".", "300", "speed", "text"),

	yes("enable-lan-visibility", "Show in the game's LAN list", "Devices in your home see this server by themselves. Use it for one server at a time.", "true", "network"),
	whole("server-port", "Port", "Every server on this computer needs its own number.", "19132", "network", 1024, 65535),
	words("server-udp-ports", "Game port (UDP)", "Normally the same number as the port above. World Builder changes both together.", "19132", "network", "text"),
	words("server-public-ip", "Public internet address", "Only for friends outside your home when a router forwards the port. Leave empty otherwise.", "", "network", "text"),
	words("server-ip", "Use only this network address", "Leave empty to use all of them.", "", "network", "text"),
	whole("server-portv6", "Old IPv6 port", "Only used by the old connection type.", "19133", "network", 1024, 65535),
	pick("transport", "Connection type", "Minecraft 26.60 and newer can only join with NetherNet.", "nethernet", "network", "nethernet", "NetherNet (new)", "raknet", "RakNet (old)"),
	yes("enable-packet-rate-limiter", "Limit message floods", "Uses the limits in packetlimitconfig.json.", "false", "network"),

	yes("server-authoritative-movement-strict", "Strict movement checks", "Harder to cheat, but laggy players get pulled back more.", "false", "fair"),
	yes("server-authoritative-dismount-strict", "Strict checks when getting off", "For boats, horses and carts.", "false", "fair"),
	yes("server-authoritative-entity-interactions-strict", "Strict checks when touching mobs and players", "", "false", "fair"),
	words("player-position-acceptance-threshold", "Allowed position difference", "Higher numbers are kinder to lag but easier to cheat.", "0.5", "fair", "float"),
	words("player-movement-action-direction-threshold", "Allowed look and hit angle", "From -1 to 1. 1 is the strictest.", "0.85", "fair", "float"),
	yes("server-authoritative-block-breaking", "Check block breaking", "The server checks how blocks are mined.", "false", "fair"),
	words("server-authoritative-block-breaking-pick-range-scalar", "Block reach multiplier", "Used with the option above. More than 1.0.", "1.5", "fair", "float"),
	pick("server-authoritative-entity-attack-request-validation", "Check attacks match the item held", "", "disabled", "fair", onOff...),
	pick("server-authoritative-entity-attack-range-validation", "Check attack distance", "", "disabled", "fair", onOff...),
	words("server-authoritative-entity-attack-range-tolerance", "Extra attack distance allowed", "", "0.5", "fair", "float"),

	yes("content-log-file-enabled", "Write add-on problems to a file", "Useful when an add-on doesn't work.", "false", "expert"),
	yes("content-log-console-output-enabled", "Show add-on problems in the console", "", "false", "expert"),
	pick("content-log-level", "How much to write down", "", "info", "expert", "error", "Errors", "warning", "Warnings", "info", "Information", "verbose", "Everything"),
	yes("block-network-ids-are-hashes", "Stable block numbers", "Leave on.", "true", "expert"),
	yes("disable-persona", "Internal: disable persona", "Mojang says this is for their own use.", "false", "expert"),
	yes("allow-outbound-script-debugging", "Script debugger: allow connect", "", "false", "expert"),
	yes("allow-inbound-script-debugging", "Script debugger: allow listen", "", "false", "expert"),
	pick("script-debugger-auto-attach", "Script debugger: attach when the world loads", "", "disabled", "expert", "disabled", "Off", "connect", "Connect", "listen", "Listen"),
	words("script-debugger-auto-attach-connect-address", "Script debugger: address to connect to", "", "", "expert", "text"),
	whole("force-inbound-debug-port", "Script debugger: listen port", "", "19144", "expert", 1024, 65535),
	words("script-debugger-auto-attach-timeout", "Script debugger: wait time", "", "", "expert", "text"),
	words("script-debugger-passcode", "Script debugger: passcode", "", "", "expert", "text"),
	words("script-debugger-listen-address", "Script debugger: listen address", "Other addresses open the debugger to your network.", "127.0.0.1", "expert", "text"),
	yes("script-watchdog-enable", "Script watchdog", "Stops add-on scripts that hang.", "true", "expert"),
	yes("script-watchdog-enable-exception-handling", "Watchdog: handle script errors", "", "true", "expert"),
	yes("script-watchdog-enable-shutdown", "Watchdog: may stop the server", "", "true", "expert"),
	yes("script-watchdog-hang-exception", "Watchdog: raise an error on a hang", "", "true", "expert"),
	whole("script-watchdog-hang-threshold", "Watchdog: hang limit (ms)", "", "10000", "expert", 0, 1000000),
	whole("script-watchdog-spike-threshold", "Watchdog: spike warning (ms)", "", "100", "expert", 0, 1000000),
	whole("script-watchdog-slow-threshold", "Watchdog: slow warning (ms)", "", "10", "expert", 0, 1000000),
	whole("script-watchdog-memory-warning", "Watchdog: memory warning (MB)", "0 turns it off.", "100", "expert", 0, 2000),
	whole("script-watchdog-memory-limit", "Watchdog: memory limit (MB)", "The world is saved and closed at this size. 0 turns it off.", "250", "expert", 0, 2000),
	yes("diagnostics-capture-auto-start", "Record diagnostics", "", "false", "expert"),
	whole("diagnostics-capture-max-files", "Diagnostics: files to keep", "", "5", "expert", 1, 1000),
	whole("diagnostics-capture-max-file-size", "Diagnostics: file size (bytes)", "", "2097152", "expert", 1, 2000000000),
	whole("sentry-rate-limit-window", "Crash reports: time window (seconds)", "", "60", "expert", 0, 1000000),
	whole("sentry-max-events-per-window", "Crash reports: most per window", "", "10", "expert", 0, 1000000),
	yes("enable-profiler", "Profiler", "", "false", "expert"),
	yes("enable-editor-network-metrics", "Editor network measurements", "", "false", "expert"),
	yes("convert-world-to-editor-project", "Turn the world into an Editor project", "Careful: this changes the world for good.", "false", "expert"),
}

var (
	floatOK = regexp.MustCompile(`^-?\d{1,6}(\.\d{1,6})?$`)
	keyOK   = regexp.MustCompile(`^[a-z0-9.-]{1,80}$`)
)

// check returns the value to store, or why it can't be used.
func check(key, val string) (string, error) {
	val = strings.TrimSpace(val)
	if !keyOK.MatchString(key) || key == "level-name" || key == "level-seed" || key == "server-name" {
		return "", errors.New("that option can't be changed here")
	}
	if len(val) > 300 || strings.ContainsAny(val, "\r\n") {
		return "", errors.New("that text is too long")
	}
	for _, f := range fields {
		if f.Key != key {
			continue
		}
		switch f.Type {
		case "bool":
			if val != "true" && val != "false" {
				return "", errors.New(f.Label + ": choose on or off")
			}
		case "choice":
			for _, o := range f.Options {
				if o[0] == val {
					return val, nil
				}
			}
			return "", errors.New(f.Label + ": pick one of the choices")
		case "int":
			n, err := strconv.Atoi(val)
			if err != nil || n < f.Min || n > f.Max {
				return "", errors.New(f.Label + ": use a number from " + strconv.Itoa(f.Min) + " to " + strconv.Itoa(f.Max))
			}
			return strconv.Itoa(n), nil
		case "float":
			if !floatOK.MatchString(val) {
				return "", errors.New(f.Label + ": use a number like " + f.Default)
			}
		}
	}
	return val, nil
}
