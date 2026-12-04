package main

import (
	"fmt"
	"math"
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
	Value   string `json:"value,omitempty"` // drawn as a big figure like the Home tiles (HolyArrs 1.3.19+)
	Text    string `json:"text"`
	Sub     string `json:"sub,omitempty"`
	TitleID int    `json:"title_id,omitempty"`
	Link    string `json:"link,omitempty"`
}

const (
	pagePath = "/plugins/" + pageID + "/" + pageID
	lowScore = 70 // below this a movie counts as worth upgrading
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
		{Value: fmt.Sprint(score100(r.Note)), Text: "/ 100", Sub: clean(sub)},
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

// WidgetCard is the Home widget: the library average as one figure drawn like a Home tile, which
// is also the link to the Fidelity page, and under it how many movies are worth upgrading.
func WidgetCard(s *Snapshot) Card {
	if len(s.Rows) == 0 {
		return Card{Title: "Fidelity", Rows: []CardRow{{Text: "No movie file to score yet"}}}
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
	sub := "Nothing to upgrade"
	switch low {
	case 0:
	case 1:
		sub = fmt.Sprintf("1 movie under %d could be upgraded", lowScore)
	default:
		sub = fmt.Sprintf("%d movies under %d could be upgraded", low, lowScore)
	}
	return Card{Title: "Fidelity", Rows: []CardRow{
		{Value: fmt.Sprint(avg), Text: "/ 100 · library average", Sub: sub, Link: pagePath},
	}}
}
