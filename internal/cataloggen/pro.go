package cataloggen

import (
	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

// ProTeam is one verified professional-league roster entry. These rosters
// (NFL 32, CFL 9, UFL 8) were verified per PROVENANCE.md against league
// sources and are stable across seasons; conference and division are empty
// because FBS/FCS subdivisions are NCAA-only concepts. Historical names
// are carried over unchanged from the previous verified catalogue.
type ProTeam struct {
	ID              string
	Competition     domain.Competition
	City            string
	Nickname        string
	Abbreviations   []string
	Aliases         []string
	HistoricalNames []domain.HistoricalName
}

func proTeams(comp domain.Competition) []ProTeam {
	all := []ProTeam{
		// ---- NFL (32) ----
		{ID: "nfl.arizona_cardinals", Competition: domain.NFL, City: "Arizona", Nickname: "Cardinals", Abbreviations: []string{"ARI"}, Aliases: []string{"Cardinals", "Arizona"}},
		{ID: "nfl.atlanta_falcons", Competition: domain.NFL, City: "Atlanta", Nickname: "Falcons", Abbreviations: []string{"ATL"}, Aliases: []string{"Falcons", "Atlanta"}},
		{ID: "nfl.baltimore_ravens", Competition: domain.NFL, City: "Baltimore", Nickname: "Ravens", Abbreviations: []string{"BAL"}, Aliases: []string{"Ravens", "Baltimore"}},
		{ID: "nfl.buffalo_bills", Competition: domain.NFL, City: "Buffalo", Nickname: "Bills", Abbreviations: []string{"BUF"}, Aliases: []string{"Bills", "Buffalo"}},
		{ID: "nfl.carolina_panthers", Competition: domain.NFL, City: "Carolina", Nickname: "Panthers", Abbreviations: []string{"CAR"}, Aliases: []string{"Panthers", "Carolina"}},
		{ID: "nfl.chicago_bears", Competition: domain.NFL, City: "Chicago", Nickname: "Bears", Abbreviations: []string{"CHI"}, Aliases: []string{"Bears", "Chicago"}},
		{ID: "nfl.cincinnati_bengals", Competition: domain.NFL, City: "Cincinnati", Nickname: "Bengals", Abbreviations: []string{"CIN"}, Aliases: []string{"Bengals", "Cincinnati"}},
		{ID: "nfl.cleveland_browns", Competition: domain.NFL, City: "Cleveland", Nickname: "Browns", Abbreviations: []string{"CLE"}, Aliases: []string{"Browns", "Cleveland"}},
		{ID: "nfl.dallas_cowboys", Competition: domain.NFL, City: "Dallas", Nickname: "Cowboys", Abbreviations: []string{"DAL"}, Aliases: []string{"Cowboys", "Dallas"}},
		{ID: "nfl.denver_broncos", Competition: domain.NFL, City: "Denver", Nickname: "Broncos", Abbreviations: []string{"DEN"}, Aliases: []string{"Broncos", "Denver"}},
		{ID: "nfl.detroit_lions", Competition: domain.NFL, City: "Detroit", Nickname: "Lions", Abbreviations: []string{"DET"}, Aliases: []string{"Lions", "Detroit"}},
		{ID: "nfl.green_bay_packers", Competition: domain.NFL, City: "Green Bay", Nickname: "Packers", Abbreviations: []string{"GB"}, Aliases: []string{"Packers", "Green Bay"}},
		{ID: "nfl.houston_texans", Competition: domain.NFL, City: "Houston", Nickname: "Texans", Abbreviations: []string{"HOU"}, Aliases: []string{"Texans", "Houston"}},
		{ID: "nfl.indianapolis_colts", Competition: domain.NFL, City: "Indianapolis", Nickname: "Colts", Abbreviations: []string{"IND"}, Aliases: []string{"Colts", "Indianapolis"},
			HistoricalNames: []domain.HistoricalName{
				{Name: "Baltimore Colts", From: "1953", To: "1983", Note: "franchise relocated from Baltimore to Indianapolis after the 1983 season"},
			}},
		{ID: "nfl.jacksonville_jaguars", Competition: domain.NFL, City: "Jacksonville", Nickname: "Jaguars", Abbreviations: []string{"JAX"}, Aliases: []string{"Jaguars", "Jacksonville"}},
		{ID: "nfl.kansas_city_chiefs", Competition: domain.NFL, City: "Kansas City", Nickname: "Chiefs", Abbreviations: []string{"KC"}, Aliases: []string{"Chiefs", "Kansas City"}},
		{ID: "nfl.las_vegas_raiders", Competition: domain.NFL, City: "Las Vegas", Nickname: "Raiders", Abbreviations: []string{"LV"}, Aliases: []string{"Raiders", "Las Vegas"},
			HistoricalNames: []domain.HistoricalName{
				{Name: "Oakland Raiders", From: "1960", To: "1981"},
				{Name: "Los Angeles Raiders", From: "1982", To: "1994"},
				{Name: "Oakland Raiders", From: "1995", To: "1999", Note: "franchise returned to the Bay Area in 1995 before moving to Las Vegas"},
			}},
		{ID: "nfl.los_angeles_chargers", Competition: domain.NFL, City: "Los Angeles", Nickname: "Chargers", Abbreviations: []string{"LAC"}, Aliases: []string{"Chargers", "Los Angeles"},
			HistoricalNames: []domain.HistoricalName{
				{Name: "San Diego Chargers", From: "1961", To: "2016", Note: "franchise relocated to Los Angeles for the 2017 season"},
			}},
		{ID: "nfl.los_angeles_rams", Competition: domain.NFL, City: "Los Angeles", Nickname: "Rams", Abbreviations: []string{"LAR"}, Aliases: []string{"Rams", "Los Angeles"},
			HistoricalNames: []domain.HistoricalName{
				{Name: "St. Louis Rams", From: "1995", To: "2015", Note: "franchise returned to Los Angeles for the 2016 season"},
			}},
		{ID: "nfl.miami_dolphins", Competition: domain.NFL, City: "Miami", Nickname: "Dolphins", Abbreviations: []string{"MIA"}, Aliases: []string{"Dolphins", "Miami"}},
		{ID: "nfl.minnesota_vikings", Competition: domain.NFL, City: "Minnesota", Nickname: "Vikings", Abbreviations: []string{"MIN"}, Aliases: []string{"Vikings", "Minnesota"}},
		{ID: "nfl.new_england_patriots", Competition: domain.NFL, City: "New England", Nickname: "Patriots", Abbreviations: []string{"NE"}, Aliases: []string{"Patriots", "New England"},
			HistoricalNames: []domain.HistoricalName{
				{Name: "Boston Patriots", From: "1960", To: "1969", Note: "rebranded New England Patriots in 1971 after moving to Foxborough, Massachusetts"},
			}},
		{ID: "nfl.new_orleans_saints", Competition: domain.NFL, City: "New Orleans", Nickname: "Saints", Abbreviations: []string{"NO"}, Aliases: []string{"Saints", "New Orleans"}},
		{ID: "nfl.new_york_giants", Competition: domain.NFL, City: "New York", Nickname: "Giants", Abbreviations: []string{"NYG"}, Aliases: []string{"Giants", "New York"}},
		{ID: "nfl.new_york_jets", Competition: domain.NFL, City: "New York", Nickname: "Jets", Abbreviations: []string{"NYJ"}, Aliases: []string{"Jets", "New York"}},
		{ID: "nfl.philadelphia_eagles", Competition: domain.NFL, City: "Philadelphia", Nickname: "Eagles", Abbreviations: []string{"PHI"}, Aliases: []string{"Eagles", "Philadelphia"}},
		{ID: "nfl.pittsburgh_steelers", Competition: domain.NFL, City: "Pittsburgh", Nickname: "Steelers", Abbreviations: []string{"PIT"}, Aliases: []string{"Steelers", "Pittsburgh"}},
		{ID: "nfl.san_francisco_49ers", Competition: domain.NFL, City: "San Francisco", Nickname: "49ers", Abbreviations: []string{"SF"}, Aliases: []string{"49ers", "San Francisco"}},
		{ID: "nfl.seattle_seahawks", Competition: domain.NFL, City: "Seattle", Nickname: "Seahawks", Abbreviations: []string{"SEA"}, Aliases: []string{"Seahawks", "Seattle"}},
		{ID: "nfl.tampa_bay_buccaneers", Competition: domain.NFL, City: "Tampa Bay", Nickname: "Buccaneers", Abbreviations: []string{"TB"}, Aliases: []string{"Buccaneers", "Tampa Bay"}},
		{ID: "nfl.tennessee_titans", Competition: domain.NFL, City: "Tennessee", Nickname: "Titans", Abbreviations: []string{"TEN"}, Aliases: []string{"Titans", "Tennessee"},
			HistoricalNames: []domain.HistoricalName{
				{Name: "Houston Oilers", From: "1960", To: "1997", Note: "successor franchise of the Houston Oilers; renamed before the 1999 season"},
				{Name: "Tennessee Oilers", From: "1998", To: "1998"},
			}},
		{ID: "nfl.washington_commanders", Competition: domain.NFL, City: "Washington", Nickname: "Commanders", Abbreviations: []string{"WSH"}, Aliases: []string{"Commanders", "Washington"},
			HistoricalNames: []domain.HistoricalName{
				{Name: "Washington Redskins", From: "1933", To: "2020", Note: "renamed Washington Commanders in 2022"},
				{Name: "Washington", From: "1961", To: "2021", Note: "common short form used across the franchise's history"},
			}},

		// ---- CFL (9) ----
		{ID: "cfl.bc_lions", Competition: domain.CFL, City: "BC", Nickname: "Lions", Aliases: []string{"Lions", "British Columbia Lions", "BC"}},
		{ID: "cfl.calgary_stampeders", Competition: domain.CFL, City: "Calgary", Nickname: "Stampeders", Aliases: []string{"Stampeders", "Calgary"}},
		{ID: "cfl.edmonton_elks", Competition: domain.CFL, City: "Edmonton", Nickname: "Elks", Aliases: []string{"Elks", "Edmonton"},
			HistoricalNames: []domain.HistoricalName{
				{Name: "Edmonton Eskimos", From: "1949", To: "2021", Note: "rebranded Edmonton Elks in 2022"},
			}},
		{ID: "cfl.saskatchewan_roughriders", Competition: domain.CFL, City: "Saskatchewan", Nickname: "Roughriders", Aliases: []string{"Roughriders", "Saskatchewan"}},
		{ID: "cfl.winnipeg_blue_bombers", Competition: domain.CFL, City: "Winnipeg", Nickname: "Blue Bombers", Aliases: []string{"Blue Bombers", "Winnipeg"}},
		{ID: "cfl.hamilton_tiger_cats", Competition: domain.CFL, City: "Hamilton", Nickname: "Tiger-Cats", Aliases: []string{"Tiger-Cats", "Hamilton"}},
		{ID: "cfl.toronto_argonauts", Competition: domain.CFL, City: "Toronto", Nickname: "Argonauts", Aliases: []string{"Argonauts", "Argos", "Toronto"}},
		{ID: "cfl.ottawa_redblacks", Competition: domain.CFL, City: "Ottawa", Nickname: "Redblacks", Aliases: []string{"Redblacks", "Ottawa"}},
		{ID: "cfl.montreal_alouettes", Competition: domain.CFL, City: "Montreal", Nickname: "Alouettes", Aliases: []string{"Alouettes", "Montréal Alouettes", "Montreal", "Montréal"}},

		// ---- UFL (8) ----
		{ID: "ufl.birmingham_stallions", Competition: domain.UFL, City: "Birmingham", Nickname: "Stallions", Aliases: []string{"Stallions", "Birmingham"}},
		{ID: "ufl.columbus_aviators", Competition: domain.UFL, City: "Columbus", Nickname: "Aviators", Aliases: []string{"Aviators", "Columbus"}},
		{ID: "ufl.dallas_renegades", Competition: domain.UFL, City: "Dallas", Nickname: "Renegades", Aliases: []string{"Renegades", "Dallas"},
			HistoricalNames: []domain.HistoricalName{
				{Name: "Arlington Renegades", From: "2024", To: "2025", Note: "rebranded back to Dallas Renegades for the 2026 UFL season"},
			}},
		{ID: "ufl.dc_defenders", Competition: domain.UFL, City: "DC", Nickname: "Defenders", Aliases: []string{"Defenders", "DC"}},
		{ID: "ufl.houston_gamblers", Competition: domain.UFL, City: "Houston", Nickname: "Gamblers", Aliases: []string{"Gamblers", "Houston"},
			HistoricalNames: []domain.HistoricalName{
				{Name: "Houston Roughnecks", From: "2024", To: "2025", Note: "rebranded back to Houston Gamblers for the 2026 UFL season"},
			}},
		{ID: "ufl.louisville_kings", Competition: domain.UFL, City: "Louisville", Nickname: "Kings", Aliases: []string{"Kings", "Louisville"}},
		{ID: "ufl.orlando_storm", Competition: domain.UFL, City: "Orlando", Nickname: "Storm", Aliases: []string{"Storm", "Orlando"}},
		{ID: "ufl.st_louis_battlehawks", Competition: domain.UFL, City: "St. Louis", Nickname: "Battlehawks", Aliases: []string{"Battlehawks", "St. Louis"}},
	}
	var out []ProTeam
	for _, t := range all {
		if t.Competition == comp {
			out = append(out, t)
		}
	}
	return out
}
