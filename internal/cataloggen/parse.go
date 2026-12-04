// Package cataloggen is the deterministic generator tool that produces the
// per-league and per-conference team catalogue files embedded by
// internal/catalog. It parses official NCAA FBS/FCS standings HTML (fetched
// live from ncaa.com or read from local snapshots) and merges it with the
// verified team metadata table in enrichment.go and the verified
// professional rosters in pro.go to emit JSON files with a stable,
// deterministic serialization.
package cataloggen

import (
	"fmt"
	"regexp"
	"strings"

	"html"
)

// ConferenceBlock is one conference section of an NCAA standings page: the
// conference label as displayed on the page and the team names in the
// order the page lists them.
type ConferenceBlock struct {
	Label string
	Teams []string
}

var (
	figureRE  = regexp.MustCompile(`(?s)<figure class="standings-conference">(.*?)</figure>`)
	logoSRCRE = regexp.MustCompile(`<img[^>]+src="[^"]*/conferences/([^/"]+)\.(?:png|svg)"`)
	teamRE    = regexp.MustCompile(`(?s)<td class="standings-team"><img[^>]*>([^<]+)</td>`)
)

// ParseStandingsHTML parses one official NCAA standings page (FBS or FCS)
// and returns the conference blocks in page order. The page is
// server-rendered Drupal HTML: each conference is a
// <figure class="standings-conference"> heading (containing the conference
// logo and label) immediately followed by a <div class="table-wrap">
// holding the conference table, whose team rows are
// <td class="standings-team"> cells.
func ParseStandingsHTML(page string) ([]ConferenceBlock, error) {
	figs := figureRE.FindAllStringSubmatchIndex(page, -1)
	if len(figs) == 0 {
		return nil, fmt.Errorf("no standings-conference figures found in HTML")
	}
	var blocks []ConferenceBlock
	for i, f := range figs {
		// The block runs from the end of this figure tag to the start of
		// the next figure (or end of document).
		end := len(page)
		if i+1 < len(figs) {
			end = figs[i+1][0]
		}
		head := page[f[2]:f[3]]
		body := page[f[1]:end]

		label := labelAfterImg(head)
		if label == "" {
			return nil, fmt.Errorf("standings-conference figure has no label")
		}
		teams := teamRE.FindAllStringSubmatch(body, -1)
		block := ConferenceBlock{Label: html.UnescapeString(label)}
		for _, t := range teams {
			name := strings.TrimSpace(html.UnescapeString(t[1]))
			if name == "" {
				continue
			}
			block.Teams = append(block.Teams, name)
		}
		if len(block.Teams) == 0 {
			return nil, fmt.Errorf("conference %q has no team rows", label)
		}
		blocks = append(blocks, block)
	}
	return blocks, nil
}

// labelAfterImg returns the conference label text inside a figure tag:
// the text after the logo <img> element.
func labelAfterImg(figure string) string {
	idx := strings.Index(figure, ">")
	if idx < 0 {
		return ""
	}
	// Walk past the img tag's closing '>'.
	rest := figure[idx+1:]
	if i := strings.Index(rest, "</figure>"); i >= 0 {
		rest = rest[:i]
	}
	return strings.TrimSpace(stripTags(rest))
}

func stripTags(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch r {
		case '<':
			inTag = true
		case '>':
			inTag = false
		default:
			if !inTag {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}
