// This file is a fixture for consumer42_test.go, not part of the module build:
// the go command ignores testdata/, so nothing here is compiled until the test
// copies it into a throwaway module and builds it against the public facade.
//
// phins-news-engine's wire types. Everything a consumer owns lives here: the
// field names come from its feed schema, the league codes come from its
// publisher configuration, and the timestamps come from its ingest pipeline.
//
// The point of a second consumer is that none of this is allowed to reach this
// library. A single consumer can be served by an API that accidentally mirrors
// that consumer's schema; a second, differently shaped consumer is the only
// honest way to find out whether the public surface is a library API or one
// application's data model wearing a package name (#42).
package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Story is one record as phins-news-engine's feed pipeline holds it. Its field
// names are the consumer's own and are never mapped onto this library's names
// by the library.
type Story struct {
	GUID       string `json:"guid"`
	League     string `json:"league"`
	Headline   string `json:"headline"`
	Standfirst string `json:"standfirst"`
	Body       string `json:"body"`
	// Published is when the feed published the record. Indexed is when the
	// consumer's crawler indexed it. Neither is the moment the event happened,
	// which is why EventDay exists separately.
	Published string `json:"published"`
	Indexed   string `json:"indexed"`
	// EventDay is the consumer's verified calendar date for the event, in
	// YYYY-MM-DD, or empty when the consumer has not verified one. The library
	// reports a missing day as structured evidence; it never infers one.
	EventDay string `json:"event_day"`
	Zone     string `json:"zone"`
}

// publishedTime parses the record's publication instant. Both adapters go
// through this helper so the two differ in *how* they map a record rather than
// in how they read a clock.
func publishedTime(s Story) (time.Time, error) {
	at, err := time.Parse(time.RFC3339, s.Published)
	if err != nil {
		return time.Time{}, fmt.Errorf("story %s: parsing published %q: %w", s.GUID, s.Published, err)
	}
	return at.UTC(), nil
}

// leagueCode maps the consumer's feed league code onto this library's
// competition. The mapping table belongs to the consumer: the library offers no
// league vocabulary of its own to translate from, which is the correct
// division — a library that guessed the consumer's codes would be the thing
// leaking into the core.
func leagueCode(feed string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(feed)) {
	case "nfl", "nf":
		return "NFL", nil
	case "ncaa", "ncf", "college":
		return "NCAA", nil
	case "cfl":
		return "CFL", nil
	case "ufl":
		return "UFL", nil
	default:
		return "", fmt.Errorf("story league %q is not one of this consumer's feed codes", feed)
	}
}

// decodeFeed parses the consumer's feed document. The consumer owns decoding;
// the library receives articles, never this shape.
func decodeFeed(document string) ([]Story, error) {
	var stories []Story
	dec := json.NewDecoder(strings.NewReader(document))
	// DisallowUnknownFields makes the consumer notice a feed field it has no
	// mapping for instead of silently dropping it.
	dec.DisallowUnknownFields()
	if err := dec.Decode(&stories); err != nil {
		return nil, fmt.Errorf("decoding the feed: %w", err)
	}
	if len(stories) == 0 {
		return nil, fmt.Errorf("decoding the feed: the document holds no stories")
	}
	return stories, nil
}
