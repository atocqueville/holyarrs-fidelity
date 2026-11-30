package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// Card is what HolyArrs draws for a Home widget or a title page section. It is plain data:
// HolyArrs refuses markup, text over 200 characters, more than 20 rows and unknown fields.
type Card struct {
	Title string    `json:"title"`
	Rows  []CardRow `json:"rows"`
}

// CardRow is one line of a Card. Link is a page inside HolyArrs, TitleID opens a title.
type CardRow struct {
	Text    string `json:"text"`
	Sub     string `json:"sub,omitempty"`
	TitleID int    `json:"title_id,omitempty"`
	Link    string `json:"link,omitempty"`
}

const (
	pagePath    = "/plugins/" + pageID + "/" + pageID
	widgetWorst = 5  // movies listed in the Home widget
	lowScore    = 70 // below this a movie counts as worth upgrading
)

func score100(note float64) int { return int(math.Round(note * 10)) }

// clean keeps a text inside what HolyArrs accepts.
func clean(s string) string {
	s = strings.NewReplacer("<", "", ">", "").Replace(s)
	if r := []rune(s); len(r) > 200 {
		s = string(r[:199]) + "…"
	}
	return s
}

// SectionCard is the card on a movie's page: its score and what holds it back.
func SectionCard(r Row) Card {
	sub := fmt.Sprintf("%s · %s · %.1f Mb/s · %s %s", resLabel(r.Res), codecName(r.Video), r.Mbps, strings.ToUpper(r.Audio), r.Chans)
	if r.Estimated {
		sub += " · estimated from the release name"
	}
	return Card{Title: "Fidelity", Rows: []CardRow{
		{Text: fmt.Sprintf("%d / 100", score100(r.Note)), Sub: clean(sub)},
		{Text: clean(r.Limit.Head), Sub: clean(r.Limit.Detail)},
	}}
}

// FindRow returns the movie with this title id.
func (s *Snapshot) FindRow(id int) (Row, bool) {
	if id == 0 {
		return Row{}, false
	}
	for _, r := range s.Rows {
		if r.ID == id {
			return r, true
		}
	}
	return Row{}, false
}

// WidgetCard is the Home widget: the library average and the lowest scores.
func WidgetCard(s *Snapshot) Card {
	c := Card{Title: "Fidelity", Rows: []CardRow{}}
	if len(s.Rows) == 0 {
		c.Rows = append(c.Rows, CardRow{Text: "No movie file to score yet"})
		return c
	}
	sum, low := 0, 0
	for _, r := range s.Rows {
		n := score100(r.Note)
		sum += n
		if n < lowScore {
			low++
		}
	}
	avg := int(math.Round(float64(sum) / float64(len(s.Rows))))
	c.Rows = append(c.Rows, CardRow{
		Text: fmt.Sprintf("Library average: %d / 100", avg),
		Sub:  fmt.Sprintf("%d movies scored, %d under %d", len(s.Rows), low, lowScore),
	})
	rows := append([]Row(nil), s.Rows...)
	sort.SliceStable(rows, func(a, b int) bool { return rows[a].Note < rows[b].Note })
	n := 0
	for _, r := range rows {
		if r.ID == 0 || n == widgetWorst {
			continue
		}
		n++
		c.Rows = append(c.Rows, CardRow{
			Text:    clean(r.Film),
			Sub:     fmt.Sprintf("%d / 100 · %s", score100(r.Note), r.Limit.Short),
			TitleID: r.ID,
		})
	}
	c.Rows = append(c.Rows, CardRow{Text: "Open the full list", Link: pagePath})
	return c
}
