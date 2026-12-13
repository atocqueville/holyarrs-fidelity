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
// is also the link to the Fidelity page, and under it how many files are worth upgrading. Every file
// counts once, a movie as much as an episode, so the figure is the average score of all the files and
// a long show weighs what its episodes weigh.
func WidgetCard(s *Snapshot) Card {
	movies, episodes := len(s.Rows), 0
	sum, low := 0, 0
	for _, r := range s.Rows {
		n := score100(r.Note)
		sum += n
		if n < lowScore {
			low++
		}
	}
	for _, r := range s.Shows {
		episodes += r.Episodes
		sum += r.Points
		low += r.Weak
	}
	files := movies + episodes
	if files == 0 {
		return Card{Title: "Fidelity", Rows: []CardRow{{Text: "No file to score yet"}}}
	}
	avg := int(math.Round(float64(sum) / float64(files)))
	sub := "Nothing to upgrade"
	switch low {
	case 0:
	case 1:
		sub = fmt.Sprintf("1 file under %d could be upgraded", lowScore)
	default:
		sub = fmt.Sprintf("%s files under %d could be upgraded", thousands(low), lowScore)
	}
	return Card{Title: "Fidelity", Rows: []CardRow{
		{Value: fmt.Sprint(avg), Text: "/ 100 · library average", Sub: clean(libraryCount(movies, episodes) + " · " + sub), Link: pagePath},
	}}
}

// libraryCount says what the average covers: "1,200 movies and 3,400 episodes".
func libraryCount(movies, episodes int) string {
	var parts []string
	if movies > 0 {
		parts = append(parts, plural(movies, "movie"))
	}
	if episodes > 0 {
		parts = append(parts, plural(episodes, "episode"))
	}
	return strings.Join(parts, " and ")
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return thousands(n) + " " + noun + "s"
}

// thousands writes 12345 as 12,345.
func thousands(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
