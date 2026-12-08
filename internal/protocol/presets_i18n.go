package protocol

// presetMore holds the presets' texts in the languages beyond Persian and
// English, one map per language (presets_<code>.go): "desc.<preset id>",
// "label.<field key>", "hint.<field key>" and "opt.<field key>.<n>" (the
// n-th option's label, from 0).
var presetMore = map[string]map[string]string{}

func more(lang, key string) (string, bool) {
	v, ok := presetMore[lang][key]
	return v, ok && v != ""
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
		if v, ok := more(lang, "desc."+p.ID); ok {
			return v
		}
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
	p.Desc = p.DescIn(lang)
	fields := make([]Field, len(p.Fields))
	for i, f := range p.Fields {
		if v, ok := more(lang, "label."+f.Key); ok {
			f.Label = v
		}
		if v, ok := more(lang, "hint."+f.Key); ok && f.Hint != "" {
			f.Hint = v
		}
		if len(f.OptionLabels) > 0 {
			labels := make([]string, len(f.OptionLabels))
			for j, o := range f.OptionLabels {
				labels[j] = o
				if v, ok := more(lang, "opt."+f.Key+"."+itoa(j)); ok {
					labels[j] = v
				}
			}
			f.OptionLabels = labels
		}
		fields[i] = f
	}
	p.Fields = fields
	return p
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}
