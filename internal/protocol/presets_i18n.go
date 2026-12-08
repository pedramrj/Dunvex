package protocol

// presetMore holds the presets' texts in the languages beyond Persian and
// English, one map per language (presets_<code>.go), each English text
// (a description, a field's label or hint, an option's label) to its
// translation. A text whose English changes shows in English until it is
// translated again.
var presetMore = map[string]map[string]string{}

// tr is s in lang, else s.
func tr(lang, s string) string {
	if v, ok := presetMore[lang][s]; ok && v != "" {
		return v
	}
	return s
}

// DescIn is the preset's description in lang, else in English.
func (p *Preset) DescIn(lang string) string {
	switch lang {
	case "fa":
		if p.DescFa != "" {
			return p.DescFa
		}
	case "", "en":
	default:
		return tr(lang, p.Desc)
	}
	return p.Desc
}

// In is a copy of the preset whose English texts (Desc, and each field's
// Label, Hint and OptionLabels) are in lang where it has them; the Persian
// ones stay as they are. The panel shows the English ones in any language
// but Persian.
func (p Preset) In(lang string) Preset {
	if lang == "" || lang == "en" || lang == "fa" || presetMore[lang] == nil {
		return p
	}
	p.Desc = tr(lang, p.Desc)
	fields := make([]Field, len(p.Fields))
	for i, f := range p.Fields {
		f.Label = tr(lang, f.Label)
		f.Hint = tr(lang, f.Hint)
		if len(f.OptionLabels) > 0 {
			labels := make([]string, len(f.OptionLabels))
			for j, o := range f.OptionLabels {
				labels[j] = tr(lang, o)
			}
			f.OptionLabels = labels
		}
		fields[i] = f
	}
	p.Fields = fields
	return p
}

// presetTexts are every English text of the presets.
func presetTexts() map[string]bool {
	out := map[string]bool{}
	for _, p := range All() {
		out[p.Desc] = true
		for _, f := range p.Fields {
			out[f.Label] = true
			out[f.Hint] = true
			for _, o := range f.OptionLabels {
				out[o] = true
			}
		}
	}
	delete(out, "")
	return out
}
