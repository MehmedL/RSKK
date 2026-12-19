package apps

import (
	"rskk-wc/apps/index"
	"rskk-wc/apps/movielens"
	"rskk-wc/apps/wordcount"
	"rskk-wc/mr"
)

var All = map[string]mr.App{
	"wordcount": wordcount.App{},
	"index":     index.App{},
	"ratings":   movielens.Ratings{},
}
