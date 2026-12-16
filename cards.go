package main

import (
	"fmt"
	"math"
	"strings"
	"time"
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
	pagePath = "/add-ons/" + pageID + "/" + pageID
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
// is also the link to the Fidelity page, and under it the time of the last scan. Every file counts once,
// a movie as much as an episode, so the figure is the average score of all the files and a long show
// weighs what its episodes weigh. A movie that is only a download in progress has no file to score, so it is left out.
func WidgetCard(s *Snapshot) Card {
	movies, episodes := len(s.Rows), 0
	movieSum, showSum := 0, 0
	for _, r := range s.Rows {
		if r.Estimated {
			movies-- // scored from a release name, not from a file: it is not in the average
			continue
		}
		movieSum += score100(r.Note)
	}
	for _, r := range s.Shows {
		episodes += r.Episodes
		showSum += r.Points
	}
	files := movies + episodes
	if files == 0 {
		return Card{Title: "Fidelity", Rows: []CardRow{{Text: "No file to score yet"}}}
	}
	avg := func(sum, n int) int { return int(math.Round(float64(sum) / float64(n))) }
	return Card{Title: "Fidelity", Rows: []CardRow{
		{Value: fmt.Sprint(avg(movieSum+showSum, files)), Text: "/ 100 · library average", Sub: "Synced " + s.At.In(time.Local).Format("Jan 2, 15:04 MST"), Link: pagePath},
	}}
}
