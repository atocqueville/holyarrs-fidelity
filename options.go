package main

import "os"

// Options are the owner's settings: which cards Fidelity shows. HolyArrs hands each saved value
// to the plugin as HOLYARRS_PLUGIN_SETTING_<KEY> when it starts, and restarts it on every save.
type Options struct {
	Home      bool // the card on Home
	MoviePage bool // the card on each movie page
}

// LoadOptions reads the settings; a card is on unless the owner turned it off.
func LoadOptions() Options {
	on := func(key string) bool { return os.Getenv("HOLYARRS_PLUGIN_SETTING_"+key) != "false" }
	return Options{Home: on("SHOW_HOME"), MoviePage: on("SHOW_MOVIE_PAGE")}
}
