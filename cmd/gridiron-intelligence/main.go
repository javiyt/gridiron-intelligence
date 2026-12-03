package main

import (
	"encoding/json"
	"flag"
	"fmt"
	gridironintelligence "github.com/javiyt/gridiron-intelligence"
	"os"
)

func main() {
	mode := flag.String("mode", "match", "extract, match or cluster")
	config := flag.String("config", "", "optional full JSON configuration")
	flag.Parse()
	c := gridironintelligence.DefaultConfig()
	if *config != "" {
		b, err := os.ReadFile(*config)
		check(err)
		check(json.Unmarshal(b, &c))
	}
	e, err := gridironintelligence.New(c)
	check(err)
	var articles []gridironintelligence.Article
	check(json.NewDecoder(os.Stdin).Decode(&articles))
	check(gridironintelligence.ValidateArticles(articles))
	features := make([]gridironintelligence.Features, 0, len(articles))
	for _, a := range articles {
		f, err := e.Extract(a)
		check(err)
		features = append(features, f)
	}
	var result any
	switch *mode {
	case "extract":
		result = features
	case "match":
		if len(features) != 2 {
			check(fmt.Errorf("match requires exactly two articles"))
		}
		result = e.Match(features[0], features[1])
	case "cluster":
		result = e.Cluster(features)
	default:
		check(fmt.Errorf("unknown mode"))
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	check(enc.Encode(result))
}
func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
