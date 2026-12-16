package main

import (
	"strings"
)

// Theme: terminal colors + accent palette used by the manager UI.
// Order: BG FG Cursor Selection | Accent1 Accent2 Accent3 Green Yellow Red
type Theme struct {
	Name                      string
	BG, FG, Cursor, Selection string
	A1, A2, A3                string // primary / secondary / tertiary accents
	Green, Yellow, Red        string
}

var themes = []Theme{
	{"hero", "#0d0e17", "#d8dcf0", "#ff4ecd", "#3b3f66", "#ff4ecd", "#7b61ff", "#00e5ff", "#3dffa2", "#ffd166", "#ff5577"},
	{"dracula", "#282a36", "#f8f8f2", "#f8f8f0", "#44475a", "#ff79c6", "#bd93f9", "#8be9fd", "#50fa7b", "#f1fa8c", "#ff5555"},
	{"nord", "#2e3440", "#d8dee9", "#88c0d0", "#434c5e", "#b48ead", "#81a1c1", "#88c0d0", "#a3be8c", "#ebcb8b", "#bf616a"},
	{"tokyo night", "#1a1b26", "#c0caf5", "#c0caf5", "#33467c", "#bb9af7", "#7aa2f7", "#7dcfff", "#9ece6a", "#e0af68", "#f7768e"},
	{"catppuccin mocha", "#1e1e2e", "#cdd6f4", "#f5e0dc", "#45475a", "#f5c2e7", "#cba6f7", "#89dceb", "#a6e3a1", "#f9e2af", "#f38ba8"},
	{"catppuccin latte", "#eff1f5", "#4c4f69", "#dc8a78", "#ccd0da", "#ea76cb", "#8839ef", "#04a5e5", "#40a02b", "#df8e1d", "#d20f39"},
	{"one dark", "#282c34", "#abb2bf", "#528bff", "#3e4451", "#c678dd", "#61afef", "#56b6c2", "#98c379", "#e5c07b", "#e06c75"},
	{"monokai", "#272822", "#f8f8f2", "#f8f8f0", "#49483e", "#f92672", "#ae81ff", "#66d9ef", "#a6e22e", "#e6db74", "#f92672"},
	{"gruvbox", "#282828", "#ebdbb2", "#fabd2f", "#504945", "#d3869b", "#b16286", "#8ec07c", "#b8bb26", "#fabd2f", "#fb4934"},
	{"rose pine", "#191724", "#e0def4", "#e0def4", "#403d52", "#ebbcba", "#c4a7e7", "#9ccfd8", "#31748f", "#f6c177", "#eb6f92"},
	{"solarized dark", "#002b36", "#93a1a1", "#b58900", "#073642", "#d33682", "#6c71c4", "#2aa198", "#859900", "#b58900", "#dc322f"},
	{"solarized light", "#fdf6e3", "#586e75", "#b58900", "#eee8d5", "#d33682", "#6c71c4", "#2aa198", "#859900", "#b58900", "#dc322f"},
	{"github dark", "#0d1117", "#c9d1d9", "#58a6ff", "#264f78", "#f778ba", "#a371f7", "#79c0ff", "#56d364", "#e3b341", "#ff7b72"},
	{"everforest", "#2d353b", "#d3c6aa", "#d3c6aa", "#475258", "#d699b6", "#7fbbb3", "#83c092", "#a7c080", "#dbbc7f", "#e67e80"},
	{"ayu mirage", "#1f2430", "#cccac2", "#ffcc66", "#33415e", "#f28779", "#d4bfff", "#73d0ff", "#d5ff80", "#ffd173", "#ff6666"},
	{"synthwave", "#262335", "#f4eefc", "#ff7edb", "#463c6b", "#ff7edb", "#b893ce", "#36f9f6", "#72f1b8", "#fede5d", "#fe4450"},
	{"matrix", "#000a00", "#9dffb0", "#00ff41", "#003b00", "#00ff41", "#00c030", "#7dffa0", "#00ff41", "#c8ff00", "#ff3030"},
	{"light", "#fafafa", "#383a42", "#526fff", "#d0d4e8", "#a626a4", "#526fff", "#0184bc", "#50a14f", "#c18401", "#e45649"},
	{"tokyo night storm", "#24283b", "#c0caf5", "#c0caf5", "#364a82", "#bb9af7", "#7aa2f7", "#7dcfff", "#9ece6a", "#e0af68", "#f7768e"},
	{"tokyo night light", "#d5d6db", "#343b58", "#343b58", "#9699a3", "#5a4a78", "#34548a", "#0f4b6e", "#485e30", "#8f5e15", "#8c4351"},
	{"catppuccin macchiato", "#24273a", "#cad3f5", "#f4dbd6", "#494d64", "#f5bde6", "#c6a0f6", "#91d7e3", "#a6da95", "#eed49f", "#ed8796"},
	{"catppuccin frappe", "#303446", "#c6d0f5", "#f2d5cf", "#51576d", "#f4b8e4", "#ca9ee6", "#99d1db", "#a6d189", "#e5c890", "#e78284"},
	{"rose pine moon", "#232136", "#e0def4", "#56526e", "#44415a", "#ea9a97", "#c4a7e7", "#9ccfd8", "#3e8fb0", "#f6c177", "#eb6f92"},
	{"rose pine dawn", "#faf4ed", "#575279", "#9893a5", "#dfdad9", "#d7827e", "#907aa9", "#56949f", "#286983", "#ea9d34", "#b4637a"},
	{"gruvbox light", "#fbf1c7", "#3c3836", "#af3a03", "#d5c4a1", "#b16286", "#8f3f71", "#427b58", "#79740e", "#b57614", "#9d0006"},
	{"gruvbox material", "#1d2021", "#d4be98", "#d4be98", "#3c3836", "#d3869b", "#7daea3", "#89b482", "#a9b665", "#d8a657", "#ea6962"},
	{"github light", "#ffffff", "#24292f", "#0969da", "#b6d6fb", "#bf3989", "#8250df", "#0550ae", "#1a7f37", "#9a6700", "#cf222e"},
	{"github dimmed", "#22272e", "#adbac7", "#539bf5", "#264466", "#e275ad", "#b083f0", "#6cb6ff", "#57ab5a", "#c69026", "#f47067"},
	{"night owl", "#011627", "#d6deeb", "#80a4c2", "#1d3b53", "#c792ea", "#82aaff", "#7fdbca", "#addb67", "#ecc48d", "#ef5350"},
	{"palenight", "#292d3e", "#a6accd", "#ffcc00", "#444267", "#c792ea", "#82aaff", "#89ddff", "#c3e88d", "#ffcb6b", "#f07178"},
	{"material ocean", "#0f111a", "#8f93a2", "#ffcc00", "#1f2233", "#c792ea", "#82aaff", "#89ddff", "#c3e88d", "#ffcb6b", "#ff5370"},
	{"kanagawa", "#1f1f28", "#dcd7ba", "#c8c093", "#2d4f67", "#957fb8", "#7e9cd8", "#7fb4ca", "#98bb6c", "#e6c384", "#e82424"},
	{"nightfox", "#192330", "#cdcecf", "#cdcecf", "#2b3b51", "#baa1e2", "#719cd6", "#63cdcf", "#81b29a", "#dbc074", "#c94f6d"},
	{"oceanic next", "#1b2b34", "#d8dee9", "#c0c5ce", "#4f5b66", "#c594c5", "#6699cc", "#5fb3b3", "#99c794", "#fac863", "#ec5f67"},
	{"horizon", "#1c1e26", "#cbced0", "#e95678", "#2e303e", "#ee64ac", "#b877db", "#25b2bc", "#29d398", "#fab795", "#e95678"},
	{"cobalt2", "#193549", "#ffffff", "#ffc600", "#0d3a58", "#ff628c", "#9a5feb", "#80fcff", "#3ad900", "#ffc600", "#ff2c70"},
	{"tomorrow night", "#1d1f21", "#c5c8c6", "#aeafad", "#373b41", "#b294bb", "#81a2be", "#8abeb7", "#b5bd68", "#f0c674", "#cc6666"},
	{"zenburn", "#3f3f3f", "#dcdccc", "#aaaaaa", "#5f5f5f", "#dc8cc3", "#8cd0d3", "#93e0e3", "#7f9f7f", "#f0dfaf", "#cc9393"},
	{"snazzy", "#1e1f29", "#ebece6", "#97979b", "#3e4452", "#ff6ac1", "#9aedfe", "#9aedfe", "#5af78e", "#f3f99d", "#ff5c57"},
	{"cyberpunk", "#0b0c10", "#e0f7ff", "#fcee0a", "#2a2f4a", "#fcee0a", "#ff2a6d", "#05d9e8", "#00ff9f", "#fcee0a", "#ff2a6d"},
	{"midnight", "#000000", "#e6e6e6", "#ffffff", "#2f3b54", "#c678dd", "#61afef", "#56b6c2", "#98c379", "#e5c07b", "#e06c75"},
	{"amber", "#120a00", "#ffb000", "#ffcc33", "#4d3300", "#ffb000", "#ff8800", "#ffd966", "#a6e22e", "#ffcc33", "#ff4d4d"},
	{"ocean", "#0a1929", "#b2bac2", "#5090d3", "#173a5e", "#ce93d8", "#66b2ff", "#4dd0e1", "#66bb6a", "#ffa726", "#f44336"},
	{"sunset", "#2b1d2f", "#f6dcc9", "#ff9e64", "#4a3552", "#ff79a8", "#c792ea", "#ffb86c", "#a6e3a1", "#ffd479", "#ff6b6b"},
	{"mint", "#10201c", "#d4f1e6", "#5eead4", "#1f4a40", "#f0abfc", "#5eead4", "#67e8f9", "#86efac", "#fde68a", "#fca5a5"},
	{"paper", "#f5f0e6", "#3b3b3b", "#c0392b", "#ddd5c0", "#a23b72", "#2e5eaa", "#1f7a8c", "#4f772d", "#b5832b", "#c0392b"},
}

func themeByName(n string) Theme {
	for _, t := range themes {
		if strings.EqualFold(t.Name, n) {
			return t
		}
	}
	return themes[0]
}

// Chrome stays neutral. Accent colors are reserved for data, selection and
// state, so every theme keeps the same visual hierarchy.
func (t Theme) surface() string { return mix(t.BG, t.FG, .06) } // bars
func (t Theme) track() string   { return mix(t.BG, t.FG, .13) } // empty progress
func (t Theme) faint() string   { return mix(t.BG, t.FG, .46) } // column titles, hints
func (t Theme) accent() string  { return mix(t.A2, t.FG, .22) } // keys and focus
func (t Theme) pill() string    { return mix(t.BG, t.A2, .34) } // active tab
func (t Theme) lift() string    { return mix(t.surface(), t.FG, .10) }
