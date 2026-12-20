// Package i18n holds the texts of the pages in German and English.
package i18n

import (
	"embed"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed *.yaml
var catalogs embed.FS

// Lang is a language Kontor speaks.
type Lang string

const (
	German  Lang = "de"
	English Lang = "en"
)

// Langs are the languages there are texts for; the first is the default.
var Langs = []Lang{German, English}

var texts = load()

func load() map[Lang]map[string]string {
	out := map[Lang]map[string]string{}
	for _, lang := range Langs {
		data, err := catalogs.ReadFile(string(lang) + ".yaml")
		if err != nil {
			panic(err)
		}
		texts := map[string]string{}
		if err := yaml.Unmarshal(data, &texts); err != nil {
			panic(fmt.Sprintf("%s.yaml: %v", lang, err))
		}
		out[lang] = texts
	}
	return out
}

// Pick returns the first language of an Accept-Language header Kontor
// speaks, else the default.
func Pick(header string) Lang {
	for _, part := range strings.Split(header, ",") {
		tag, _, _ := strings.Cut(strings.TrimSpace(part), ";")
		base, _, _ := strings.Cut(strings.ToLower(tag), "-")
		for _, lang := range Langs {
			if string(lang) == base {
				return lang
			}
		}
	}
	return Langs[0]
}

// T returns the text for key, filled like fmt.Sprintf. A missing key shows
// itself, so it is seen and not hidden.
func T(lang Lang, key string, args ...any) string {
	text, ok := texts[lang][key]
	if !ok {
		return key
	}
	if len(args) == 0 {
		return text
	}
	return fmt.Sprintf(text, args...)
}
