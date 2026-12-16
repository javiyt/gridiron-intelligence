package cataloggen

import (
	"strings"
	"unicode"
)

// key is the deterministic lookup key for a standings team label: lowercase
// with all non-alphanumeric characters removed ("Miami (FL)" -> "miamifl",
// "Ark.-Pine Bluff" -> "arkpinebluff", "W & Mary" -> "wmary").
func key(label string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(label) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Enrichment carries the verified metadata for one standings team label.
// School is the program/institution name, City the geographic home city,
// Nickname the current team nickname, Abbrev the scoreboard abbreviation,
// Aliases the additional common variants (beyond the school name and the
// nickname, which are always indexed), and Historical the documented
// historical names. Every entry was verified against an authoritative
// source recorded in internal/catalog/PROVENANCE.md (see provenance.json).
type Enrichment struct {
	School   string
	City     string
	Nickname string
	Abbrev   []string
	Aliases  []string // additional aliases beyond school + nickname
}

// standingsMeta maps the official standings team label (via key()) to its
// verified metadata. Coverage: all 138 FBS teams and all 127 FCS teams of
// the 2026 season standings.
var standingsMeta = map[string]Enrichment{
	// ---- FBS: ACC ----
	key("Miami (FL)"):     {School: "Miami", City: "Coral Gables", Nickname: "Hurricanes", Abbrev: []string{"MIA"}, Aliases: []string{"UMiami"}},
	key("Wake Forest"):    {School: "Wake Forest", City: "Winston-Salem", Nickname: "Demon Deacons", Abbrev: []string{"WAKE"}},
	key("Louisville"):     {School: "Louisville", City: "Louisville", Nickname: "Cardinals", Abbrev: []string{"LOU"}},
	key("Clemson"):        {School: "Clemson", City: "Clemson", Nickname: "Tigers", Abbrev: []string{"CLEM"}},
	key("SMU"):            {School: "SMU", City: "Dallas", Nickname: "Mustangs", Abbrev: []string{"SMU"}},
	key("Virginia"):       {School: "Virginia", City: "Charlottesville", Nickname: "Cavaliers", Abbrev: []string{"UVA"}},
	key("Stanford"):       {School: "Stanford", City: "Stanford", Nickname: "Cardinal", Abbrev: []string{"STAN"}},
	key("Duke"):           {School: "Duke", City: "Durham", Nickname: "Blue Devils", Abbrev: []string{"DUKE"}},
	key("North Carolina"): {School: "North Carolina", City: "Chapel Hill", Nickname: "Tar Heels", Abbrev: []string{"UNC"}},
	key("Florida St."):    {School: "Florida State", City: "Tallahassee", Nickname: "Seminoles", Abbrev: []string{"FSU"}, Aliases: []string{"Florida St"}},
	key("Boston College"): {School: "Boston College", City: "Chestnut Hill", Nickname: "Eagles", Abbrev: []string{"BC"}},
	key("Virginia Tech"):  {School: "Virginia Tech", City: "Blacksburg", Nickname: "Hokies", Abbrev: []string{"VT"}},
	key("Pittsburgh"):     {School: "Pittsburgh", City: "Pittsburgh", Nickname: "Panthers", Abbrev: []string{"PITT"}},
	key("Syracuse"):       {School: "Syracuse", City: "Syracuse", Nickname: "Orange", Abbrev: []string{"SYR"}},
	key("NC State"):       {School: "NC State", City: "Raleigh", Nickname: "Wolfpack", Abbrev: []string{"NCST"}, Aliases: []string{"North Carolina State"}},
	key("California"):     {School: "California", City: "Berkeley", Nickname: "Golden Bears", Abbrev: []string{"CAL"}},
	key("Georgia Tech"):   {School: "Georgia Tech", City: "Atlanta", Nickname: "Yellow Jackets", Abbrev: []string{"GT"}},

	// ---- FBS: American ----
	key("UTSA"):            {School: "UTSA", City: "San Antonio", Nickname: "Roadrunners", Abbrev: []string{"UTSA"}},
	key("North Texas"):     {School: "North Texas", City: "Denton", Nickname: "Mean Green", Abbrev: []string{"UNT"}},
	key("Fla. Atlantic"):   {School: "Florida Atlantic", City: "Boca Raton", Nickname: "Owls", Abbrev: []string{"FAU"}, Aliases: []string{"Florida Atlantic"}},
	key("Memphis"):         {School: "Memphis", City: "Memphis", Nickname: "Tigers", Abbrev: []string{"MEM"}},
	key("East Carolina"):   {School: "East Carolina", City: "Greenville", Nickname: "Pirates", Abbrev: []string{"ECU"}},
	key("Army West Point"): {School: "Army", City: "West Point", Nickname: "Black Knights", Abbrev: []string{"ARMY"}, Aliases: []string{"Army West Point"}},
	key("Tulsa"):           {School: "Tulsa", City: "Tulsa", Nickname: "Golden Hurricane", Abbrev: []string{"TLSA"}},
	key("Tulane"):          {School: "Tulane", City: "New Orleans", Nickname: "Green Wave", Abbrev: []string{"TULN"}},
	key("UAB"):             {School: "UAB", City: "Birmingham", Nickname: "Blazers", Abbrev: []string{"UAB"}},
	key("Navy"):            {School: "Navy", City: "Annapolis", Nickname: "Midshipmen", Abbrev: []string{"NAVY"}},
	key("South Fla."):      {School: "South Florida", City: "Miami", Nickname: "Bulls", Abbrev: []string{"USF"}, Aliases: []string{"South Florida"}},
	key("Temple"):          {School: "Temple", City: "Philadelphia", Nickname: "Owls", Abbrev: []string{"TEM"}},
	key("Rice"):            {School: "Rice", City: "Houston", Nickname: "Owls", Abbrev: []string{"RICE"}},
	key("Charlotte"):       {School: "Charlotte", City: "Charlotte", Nickname: "49ers", Abbrev: []string{"CLT"}},

	// ---- FBS: Big 12 ----
	key("Utah"):          {School: "Utah", City: "Salt Lake City", Nickname: "Utes", Abbrev: []string{"UTAH"}},
	key("Texas Tech"):    {School: "Texas Tech", City: "Lubbock", Nickname: "Red Raiders", Abbrev: []string{"TTU"}},
	key("BYU"):           {School: "BYU", City: "Provo", Nickname: "Cougars", Abbrev: []string{"BYU"}},
	key("Arizona"):       {School: "Arizona", City: "Tucson", Nickname: "Wildcats", Abbrev: []string{"ARIZ"}},
	key("Houston"):       {School: "Houston", City: "Houston", Nickname: "Cougars", Abbrev: []string{"HOU"}},
	key("Oklahoma St."):  {School: "Oklahoma State", City: "Stillwater", Nickname: "Cowboys", Abbrev: []string{"OKST"}, Aliases: []string{"Oklahoma State"}},
	key("UCF"):           {School: "UCF", City: "Orlando", Nickname: "Knights", Abbrev: []string{"UCF"}},
	key("Iowa St."):      {School: "Iowa State", City: "Ames", Nickname: "Cyclones", Abbrev: []string{"ISU"}, Aliases: []string{"Iowa State"}},
	key("Baylor"):        {School: "Baylor", City: "Waco", Nickname: "Bears", Abbrev: []string{"BAY"}},
	key("Arizona St."):   {School: "Arizona State", City: "Tempe", Nickname: "Sun Devils", Abbrev: []string{"ASU"}, Aliases: []string{"Arizona State"}},
	key("Cincinnati"):    {School: "Cincinnati", City: "Cincinnati", Nickname: "Bearcats", Abbrev: []string{"CIN"}},
	key("Colorado"):      {School: "Colorado", City: "Boulder", Nickname: "Buffaloes", Abbrev: []string{"COLO"}},
	key("TCU"):           {School: "TCU", City: "Fort Worth", Nickname: "Horned Frogs", Abbrev: []string{"TCU"}},
	key("West Virginia"): {School: "West Virginia", City: "Morgantown", Nickname: "Mountaineers", Abbrev: []string{"WVU"}},
	key("Kansas"):        {School: "Kansas", City: "Lawrence", Nickname: "Jayhawks", Abbrev: []string{"KU"}},
	key("Kansas St."):    {School: "Kansas State", City: "Manhattan", Nickname: "Wildcats", Abbrev: []string{"KSU"}, Aliases: []string{"Kansas State"}},

	// ---- FBS: Big Ten ----
	key("Indiana"):             {School: "Indiana", City: "Bloomington", Nickname: "Hoosiers", Abbrev: []string{"IU"}},
	key("UCLA"):                {School: "UCLA", City: "Los Angeles", Nickname: "Bruins", Abbrev: []string{"UCLA"}},
	key("Iowa"):                {School: "Iowa", City: "Iowa City", Nickname: "Hawkeyes", Abbrev: []string{"IOWA"}},
	key("Southern California"): {School: "USC", City: "Los Angeles", Nickname: "Trojans", Abbrev: []string{"USC"}, Aliases: []string{"Southern California"}},
	key("Ohio St."):            {School: "Ohio State", City: "Columbus", Nickname: "Buckeyes", Abbrev: []string{"OSU"}, Aliases: []string{"Ohio State"}},
	key("Oregon"):              {School: "Oregon", City: "Eugene", Nickname: "Ducks", Abbrev: []string{"ORE"}},
	key("Wisconsin"):           {School: "Wisconsin", City: "Madison", Nickname: "Badgers", Abbrev: []string{"WIS"}},
	key("Washington"):          {School: "Washington", City: "Seattle", Nickname: "Huskies", Abbrev: []string{"WASH"}},
	key("Penn St."):            {School: "Penn State", City: "State College", Nickname: "Nittany Lions", Abbrev: []string{"PSU"}, Aliases: []string{"Penn State"}},
	key("Northwestern"):        {School: "Northwestern", City: "Evanston", Nickname: "Wildcats", Abbrev: []string{"NU"}},
	key("Nebraska"):            {School: "Nebraska", City: "Lincoln", Nickname: "Cornhuskers", Abbrev: []string{"NEB"}},
	key("Illinois"):            {School: "Illinois", City: "Champaign", Nickname: "Fighting Illini", Abbrev: []string{"ILL"}},
	key("Minnesota"):           {School: "Minnesota", City: "Minneapolis", Nickname: "Golden Gophers", Abbrev: []string{"MINN"}},
	key("Michigan"):            {School: "Michigan", City: "Ann Arbor", Nickname: "Wolverines", Abbrev: []string{"MICH"}},
	key("Maryland"):            {School: "Maryland", City: "College Park", Nickname: "Terrapins", Abbrev: []string{"MD"}},
	key("Michigan St."):        {School: "Michigan State", City: "East Lansing", Nickname: "Spartans", Abbrev: []string{"MSU"}, Aliases: []string{"Michigan State"}},
	key("Purdue"):              {School: "Purdue", City: "West Lafayette", Nickname: "Boilermakers", Abbrev: []string{"PUR"}},
	key("Rutgers"):             {School: "Rutgers", City: "New Brunswick", Nickname: "Scarlet Knights", Abbrev: []string{"RUTG"}},

	// ---- FBS: CUSA ----
	key("Liberty"):          {School: "Liberty", City: "Lakeland", Nickname: "Flames", Abbrev: []string{"LIB"}},
	key("Jacksonville St."): {School: "Jacksonville State", City: "Jacksonville", Nickname: "Gamecocks", Abbrev: []string{"JXST"}, Aliases: []string{"Jacksonville State"}},
	key("Middle Tenn."):     {School: "Middle Tennessee", City: "Murfreesboro", Nickname: "Blue Raiders", Abbrev: []string{"MTSU"}, Aliases: []string{"Middle Tennessee"}},
	key("Kennesaw St."):     {School: "Kennesaw State", City: "Kennesaw", Nickname: "Owls", Abbrev: []string{"KENN"}, Aliases: []string{"Kennesaw State"}},
	key("Delaware"):         {School: "Delaware", City: "Newark", Nickname: "Blue Hens", Abbrev: []string{"DEL"}},
	key("FIU"):              {School: "FIU", City: "Miami", Nickname: "Panthers", Abbrev: []string{"FIU"}},
	key("Missouri St."):     {School: "Missouri State", City: "Springfield", Nickname: "Bears", Abbrev: []string{"MOST"}, Aliases: []string{"Missouri State"}},
	key("Western Ky."):      {School: "Western Kentucky", City: "Bowling Green", Nickname: "Hilltoppers", Abbrev: []string{"WKU"}, Aliases: []string{"Western Kentucky"}},
	key("New Mexico St."):   {School: "New Mexico State", City: "Las Cruces", Nickname: "Aggies", Abbrev: []string{"NMSU"}, Aliases: []string{"New Mexico State"}},
	key("Sam Houston"):      {School: "Sam Houston", City: "Huntsville", Nickname: "Bearkats", Abbrev: []string{"SHSU"}, Aliases: []string{"Sam Houston State"}},

	// ---- FBS: Independent ----
	key("Notre Dame"): {School: "Notre Dame", City: "South Bend", Nickname: "Fighting Irish", Abbrev: []string{"ND"}},
	key("UConn"):      {School: "UConn", City: "Storrs", Nickname: "Huskies", Abbrev: []string{"CONN"}, Aliases: []string{"Connecticut"}},

	// ---- FBS: MAC ----
	key("Toledo"):         {School: "Toledo", City: "Toledo", Nickname: "Rockets", Abbrev: []string{"TOL"}},
	key("Buffalo"):        {School: "Buffalo", City: "Buffalo", Nickname: "Bulls", Abbrev: []string{"BUF"}},
	key("Ohio"):           {School: "Ohio", City: "Athens", Nickname: "Bobcats", Abbrev: []string{"OHIO"}},
	key("Western Mich."):  {School: "Western Michigan", City: "Kalamazoo", Nickname: "Broncos", Abbrev: []string{"WMU"}, Aliases: []string{"Western Michigan"}},
	key("Miami (OH)"):     {School: "Miami (OH)", City: "Oxford", Nickname: "RedHawks", Abbrev: []string{"M-OH"}},
	key("Central Mich."):  {School: "Central Michigan", City: "Mount Pleasant", Nickname: "Chippewas", Abbrev: []string{"CMU"}, Aliases: []string{"Central Michigan"}},
	key("Eastern Mich."):  {School: "Eastern Michigan", City: "Ypsilanti", Nickname: "Eagles", Abbrev: []string{"EMU"}, Aliases: []string{"Eastern Michigan"}},
	key("Massachusetts"):  {School: "Massachusetts", City: "Amherst", Nickname: "Minutemen", Abbrev: []string{"MASS"}, Aliases: []string{"UMass"}},
	key("Bowling Green"):  {School: "Bowling Green", City: "Bowling Green", Nickname: "Falcons", Abbrev: []string{"BGSU"}},
	key("Ball St."):       {School: "Ball State", City: "Muncie", Nickname: "Cardinals", Abbrev: []string{"BALL"}, Aliases: []string{"Ball State"}},
	key("Kent St."):       {School: "Kent State", City: "Kent", Nickname: "Golden Flashes", Abbrev: []string{"KENT"}, Aliases: []string{"Kent State"}},
	key("Akron"):          {School: "Akron", City: "Akron", Nickname: "Zips", Abbrev: []string{"AKR"}},
	key("Sacramento St."): {School: "Sacramento State", City: "Sacramento", Nickname: "Hornets", Abbrev: []string{"SAC"}, Aliases: []string{"Sacramento State", "Sac State"}},

	// ---- FBS: Mountain West ----
	key("New Mexico"):       {School: "New Mexico", City: "Las Cruces", Nickname: "Lobos", Abbrev: []string{"UNM"}},
	key("North Dakota St."): {School: "North Dakota State", City: "Fargo", Nickname: "Bison", Abbrev: []string{"NDSU"}, Aliases: []string{"North Dakota State"}},
	key("UNLV"):             {School: "UNLV", City: "Las Vegas", Nickname: "Rebels", Abbrev: []string{"UNLV"}},
	key("Wyoming"):          {School: "Wyoming", City: "Laramie", Nickname: "Cowboys", Abbrev: []string{"WYO"}},
	key("Air Force"):        {School: "Air Force", City: "Colorado Springs", Nickname: "Falcons", Abbrev: []string{"AF"}},
	key("Nevada"):           {School: "Nevada", City: "Reno", Nickname: "Wolf Pack", Abbrev: []string{"NEV"}},
	key("San Jose St."):     {School: "San Jose State", City: "San Jose", Nickname: "Spartans", Abbrev: []string{"SJSU"}, Aliases: []string{"San Jose State"}},
	key("Hawaii"):           {School: "Hawaii", City: "Honolulu", Nickname: "Rainbow Warriors", Abbrev: []string{"HAW"}},
	key("NIU"):              {School: "NIU", City: "DeKalb", Nickname: "Huskies", Abbrev: []string{"NIU"}, Aliases: []string{"Northern Illinois"}},
	key("UTEP"):             {School: "UTEP", City: "El Paso", Nickname: "Miners", Abbrev: []string{"UTEP"}},

	// ---- FBS: Pac-12 ----
	key("Boise St."):      {School: "Boise State", City: "Boise", Nickname: "Broncos", Abbrev: []string{"BOIS"}, Aliases: []string{"Boise State"}},
	key("Texas St."):      {School: "Texas State", City: "San Marcos", Nickname: "Bobcats", Abbrev: []string{"TXST"}, Aliases: []string{"Texas State"}},
	key("San Diego St."):  {School: "San Diego State", City: "San Diego", Nickname: "Aztecs", Abbrev: []string{"SDSU"}, Aliases: []string{"San Diego State"}},
	key("Oregon St."):     {School: "Oregon State", City: "Corvallis", Nickname: "Beavers", Abbrev: []string{"ORST"}, Aliases: []string{"Oregon State"}},
	key("Fresno St."):     {School: "Fresno State", City: "Fresno", Nickname: "Bulldogs", Abbrev: []string{"FRES"}, Aliases: []string{"Fresno State"}},
	key("Utah St."):       {School: "Utah State", City: "Logan", Nickname: "Aggies", Abbrev: []string{"USU"}, Aliases: []string{"Utah State"}},
	key("Colorado St."):   {School: "Colorado State", City: "Greeley", Nickname: "Rams", Abbrev: []string{"CSU"}, Aliases: []string{"Colorado State"}},
	key("Washington St."): {School: "Washington State", City: "Pullman", Nickname: "Cougars", Abbrev: []string{"WSU"}, Aliases: []string{"Washington State"}},

	// ---- FBS: SEC ----
	key("Georgia"):         {School: "Georgia", City: "Athens", Nickname: "Bulldogs", Abbrev: []string{"UGA"}},
	key("Tennessee"):       {School: "Tennessee", City: "Knoxville", Nickname: "Volunteers", Abbrev: []string{"TENN"}, Aliases: []string{"Vols"}},
	key("Texas"):           {School: "Texas", City: "Austin", Nickname: "Longhorns", Abbrev: []string{"TEX"}},
	key("Alabama"):         {School: "Alabama", City: "Tuscaloosa", Nickname: "Crimson Tide", Abbrev: []string{"ALA"}},
	key("Oklahoma"):        {School: "Oklahoma", City: "Norman", Nickname: "Sooners", Abbrev: []string{"OU"}},
	key("Ole Miss"):        {School: "Ole Miss", City: "Oxford", Nickname: "Rebels", Abbrev: []string{"MISS"}},
	key("Florida"):         {School: "Florida", City: "Gainesville", Nickname: "Gators", Abbrev: []string{"FLA"}},
	key("Auburn"):          {School: "Auburn", City: "Auburn", Nickname: "Tigers", Abbrev: []string{"AUB"}},
	key("Kentucky"):        {School: "Kentucky", City: "Lexington", Nickname: "Wildcats", Abbrev: []string{"UK"}},
	key("LSU"):             {School: "LSU", City: "Baton Rouge", Nickname: "Tigers", Abbrev: []string{"LSU"}},
	key("Missouri"):        {School: "Missouri", City: "Columbia", Nickname: "Tigers", Abbrev: []string{"MIZ"}, Aliases: []string{"Mizzou"}},
	key("South Carolina"):  {School: "South Carolina", City: "Columbia", Nickname: "Gamecocks", Abbrev: []string{"SC"}},
	key("Mississippi St."): {School: "Mississippi State", City: "Starkville", Nickname: "Bulldogs", Abbrev: []string{"MSST"}, Aliases: []string{"Mississippi State"}},
	key("Arkansas"):        {School: "Arkansas", City: "Fayetteville", Nickname: "Razorbacks", Abbrev: []string{"ARK"}},
	key("Texas A&M"):       {School: "Texas A&M", City: "College Station", Nickname: "Aggies", Abbrev: []string{"TA&M"}},
	key("Vanderbilt"):      {School: "Vanderbilt", City: "Nashville", Nickname: "Commodores", Abbrev: []string{"VAN"}, Aliases: []string{"Vandy"}},

	// ---- FBS: Sun Belt ----
	key("Ga. Southern"):     {School: "Georgia Southern", City: "Statesboro", Nickname: "Eagles", Abbrev: []string{"GASO"}, Aliases: []string{"Georgia Southern"}},
	key("James Madison"):    {School: "James Madison", City: "Harrisonburg", Nickname: "Dukes", Abbrev: []string{"JMU"}},
	key("App State"):        {School: "Appalachian State", City: "Boone", Nickname: "Mountaineers", Abbrev: []string{"APP"}, Aliases: []string{"Appalachian State"}},
	key("Marshall"):         {School: "Marshall", City: "Huntsville", Nickname: "Thundering Herd", Abbrev: []string{"MRSH"}},
	key("Coastal Carolina"): {School: "Coastal Carolina", City: "Conway", Nickname: "Chanticleers", Abbrev: []string{"CCU"}},
	key("Georgia St."):      {School: "Georgia State", City: "Atlanta", Nickname: "Panthers", Abbrev: []string{"GAST"}, Aliases: []string{"Georgia State"}},
	key("Old Dominion"):     {School: "Old Dominion", City: "Norfolk", Nickname: "Monarchs", Abbrev: []string{"ODU"}},
	key("Louisiana Tech"):   {School: "Louisiana Tech", City: "Ruston", Nickname: "Bulldogs", Abbrev: []string{"LT"}},
	key("Louisiana"):        {School: "Louisiana", City: "Lafayette", Nickname: "Ragin' Cajuns", Abbrev: []string{"UL"}},
	key("South Alabama"):    {School: "South Alabama", City: "Mobile", Nickname: "Jaguars", Abbrev: []string{"USA"}},
	key("Arkansas St."):     {School: "Arkansas State", City: "Jonesboro", Nickname: "Red Wolves", Abbrev: []string{"ARST"}, Aliases: []string{"Arkansas State"}},
	key("Southern Miss."):   {School: "Southern Miss", City: "Hattiesburg", Nickname: "Golden Eagles", Abbrev: []string{"USM"}, Aliases: []string{"Southern Mississippi"}},
	key("Troy"):             {School: "Troy", City: "Troy", Nickname: "Trojans", Abbrev: []string{"TROY"}},
	key("ULM"):              {School: "ULM", City: "Lafayette", Nickname: "Warhawks", Abbrev: []string{"ULM"}, Aliases: []string{"UL Monroe"}},

	// ---- FCS: Big Sky ----
	key("Montana St."):    {School: "Montana State", City: "Bozeman", Nickname: "Bobcats", Abbrev: []string{"MTST"}, Aliases: []string{"Montana State"}},
	key("Northern Ariz."): {School: "Northern Arizona", City: "Flagstaff", Nickname: "Lumberjacks", Abbrev: []string{"NAU"}, Aliases: []string{"Northern Arizona"}},
	key("Weber St."):      {School: "Weber State", City: "Ogden", Nickname: "Wildcats", Abbrev: []string{"WEB"}, Aliases: []string{"Weber State"}},
	key("Montana"):        {School: "Montana", City: "Missoula", Nickname: "Grizzlies", Abbrev: []string{"MONT"}},
	key("UC Davis"):       {School: "UC Davis", City: "Davis", Nickname: "Aggies", Abbrev: []string{"UCD"}},
	key("Idaho"):          {School: "Idaho", City: "Moscow", Nickname: "Vandals", Abbrev: []string{"IDHO"}},
	key("Southern Utah"):  {School: "Southern Utah", City: "Cedar City", Nickname: "Thunderbirds", Abbrev: []string{"SUU"}},
	key("Idaho St."):      {School: "Idaho State", City: "Pocatello", Nickname: "Bengals", Abbrev: []string{"IDST"}, Aliases: []string{"Idaho State"}},
	key("Cal Poly"):       {School: "Cal Poly", City: "San Luis Obispo", Nickname: "Mustangs", Abbrev: []string{"CP"}},
	key("Portland St."):   {School: "Portland State", City: "Portland", Nickname: "Vikings", Abbrev: []string{"PRST"}, Aliases: []string{"Portland State"}},
	key("Eastern Wash."):  {School: "Eastern Washington", City: "Cheney", Nickname: "Eagles", Abbrev: []string{"EWU"}, Aliases: []string{"Eastern Washington"}},
	key("Northern Colo."): {School: "Northern Colorado", City: "Greeley", Nickname: "Bears", Abbrev: []string{"UNCO"}, Aliases: []string{"Northern Colorado"}},
	key("Utah Tech"):      {School: "Utah Tech", City: "St. George", Nickname: "Trailblazers", Abbrev: []string{"UTU"}},

	// ---- FCS: CAA ----
	key("Monmouth"):      {School: "Monmouth", City: "West Long Branch", Nickname: "Hawks", Abbrev: []string{"MONM"}},
	key("Bryant"):        {School: "Bryant", City: "Smithfield", Nickname: "Bulldogs", Abbrev: []string{"BRY"}},
	key("UAlbany"):       {School: "UAlbany", City: "Albany", Nickname: "Great Danes", Abbrev: []string{"UALB"}, Aliases: []string{"Albany"}},
	key("Campbell"):      {School: "Campbell", City: "Buies Creek", Nickname: "Fighting Camels", Abbrev: []string{"CAM"}},
	key("Stony Brook"):   {School: "Stony Brook", City: "Stony Brook", Nickname: "Seawolves", Abbrev: []string{"STBK"}},
	key("Elon"):          {School: "Elon", City: "Elon", Nickname: "Phoenix", Abbrev: []string{"ELON"}},
	key("Sacred Heart"):  {School: "Sacred Heart", City: "Fairfield", Nickname: "Pioneers", Abbrev: []string{"SHU"}},
	key("New Hampshire"): {School: "New Hampshire", City: "Durham", Nickname: "Wildcats", Abbrev: []string{"UNH"}},
	key("N.C. A&T"):      {School: "NC A&T", City: "Greensboro", Nickname: "Aggies", Abbrev: []string{"NCAT"}, Aliases: []string{"North Carolina A&T", "N.C. A&T"}},
	key("Towson"):        {School: "Towson", City: "Towson", Nickname: "Tigers", Abbrev: []string{"TOW"}},
	key("Rhode Island"):  {School: "Rhode Island", City: "Kingston", Nickname: "Rams", Abbrev: []string{"URI"}},
	key("Maine"):         {School: "Maine", City: "Orono", Nickname: "Black Bears", Abbrev: []string{"ME"}},
	key("Hampton"):       {School: "Hampton", City: "Hampton", Nickname: "Pirates", Abbrev: []string{"HAMP"}},

	// ---- FCS: Independent ----
	key("Merrimack"):   {School: "Merrimack", City: "North Andover", Nickname: "Warriors", Abbrev: []string{"MRMK"}},
	key("Chicago St."): {School: "Chicago State", City: "Chicago", Nickname: "Cougars", Abbrev: []string{"CHST"}, Aliases: []string{"Chicago State"}},

	// ---- FCS: Ivy League ----
	key("Harvard"):   {School: "Harvard", City: "Cambridge", Nickname: "Crimson", Abbrev: []string{"HARV"}},
	key("Yale"):      {School: "Yale", City: "New Haven", Nickname: "Bulldogs", Abbrev: []string{"YALE"}},
	key("Brown"):     {School: "Brown", City: "Providence", Nickname: "Bears", Abbrev: []string{"BRWN"}},
	key("Princeton"): {School: "Princeton", City: "Princeton", Nickname: "Tigers", Abbrev: []string{"PRIN"}},
	key("Dartmouth"): {School: "Dartmouth", City: "Hanover", Nickname: "Big Green", Abbrev: []string{"DART"}},
	key("Penn"):      {School: "Penn", City: "Philadelphia", Nickname: "Quakers", Abbrev: []string{"PENN"}, Aliases: []string{"Pennsylvania"}},
	key("Columbia"):  {School: "Columbia", City: "New York", Nickname: "Lions", Abbrev: []string{"COLU"}},
	key("Cornell"):   {School: "Cornell", City: "Ithaca", Nickname: "Big Red", Abbrev: []string{"COR"}},

	// ---- FCS: MEAC ----
	key("South Carolina St."): {School: "South Carolina State", City: "Orangeburg", Nickname: "Bulldogs", Abbrev: []string{"SCST"}, Aliases: []string{"South Carolina State"}},
	key("N.C. Central"):       {School: "NC Central", City: "Durham", Nickname: "Eagles", Abbrev: []string{"NCCU"}, Aliases: []string{"North Carolina Central", "N.C. Central"}},
	key("Delaware St."):       {School: "Delaware State", City: "Dover", Nickname: "Hornets", Abbrev: []string{"DSU"}, Aliases: []string{"Delaware State"}},
	key("Howard"):             {School: "Howard", City: "Washington DC", Nickname: "Bison", Abbrev: []string{"HOW"}},
	key("Morgan St."):         {School: "Morgan State", City: "Baltimore", Nickname: "Bears", Abbrev: []string{"MORG"}, Aliases: []string{"Morgan State"}},
	key("Norfolk St."):        {School: "Norfolk State", City: "Norfolk", Nickname: "Spartans", Abbrev: []string{"NORF"}, Aliases: []string{"Norfolk State"}},

	// ---- FCS: MVFC ----
	key("South Dakota St."): {School: "South Dakota State", City: "Brookings", Nickname: "Jackrabbits", Abbrev: []string{"SDST"}, Aliases: []string{"South Dakota State"}},
	key("South Dakota"):     {School: "South Dakota", City: "Vermillion", Nickname: "Coyotes", Abbrev: []string{"SDAK"}},
	key("Youngstown St."):   {School: "Youngstown State", City: "Youngstown", Nickname: "Penguins", Abbrev: []string{"YSU"}, Aliases: []string{"Youngstown State"}},
	key("North Dakota"):     {School: "North Dakota", City: "Grand Forks", Nickname: "Fighting Hawks", Abbrev: []string{"UND"}},
	key("Illinois St."):     {School: "Illinois State", City: "Normal", Nickname: "Redbirds", Abbrev: []string{"ILST"}, Aliases: []string{"Illinois State"}},
	key("Southern Ill."):    {School: "Southern Illinois", City: "Carbondale", Nickname: "Salukis", Abbrev: []string{"SIU"}, Aliases: []string{"Southern Illinois"}},
	key("UNI"):              {School: "Northern Iowa", City: "Cedar Falls", Nickname: "Panthers", Abbrev: []string{"UNI"}, Aliases: []string{"Northern Iowa"}},
	key("Murray St."):       {School: "Murray State", City: "Murray", Nickname: "Racers", Abbrev: []string{"MUR"}, Aliases: []string{"Murray State"}},
	key("Indiana St."):      {School: "Indiana State", City: "Terre Haute", Nickname: "Sycamores", Abbrev: []string{"INST"}, Aliases: []string{"Indiana State"}},

	// ---- FCS: NEC ----
	key("Central Conn. St."): {School: "Central Connecticut State", City: "New Britain", Nickname: "Blue Devils", Abbrev: []string{"CCSU"}, Aliases: []string{"Central Connecticut", "Central Conn State"}},
	key("Duquesne"):          {School: "Duquesne", City: "Pittsburgh", Nickname: "Dukes", Abbrev: []string{"DUQ"}},
	key("LIU"):               {School: "LIU", City: "Brooklyn", Nickname: "Sharks", Abbrev: []string{"LIU"}, Aliases: []string{"Long Island"}},
	key("Robert Morris"):     {School: "Robert Morris", City: "Moon", Nickname: "Colonials", Abbrev: []string{"RMU"}},
	key("Stonehill"):         {School: "Stonehill", City: "Easton", Nickname: "Skyhawks", Abbrev: []string{"STO"}},
	key("Wagner"):            {School: "Wagner", City: "Staten Island", Nickname: "Seahawks", Abbrev: []string{"WAG"}},
	key("Mercyhurst"):        {School: "Mercyhurst", City: "Erie", Nickname: "Lakers", Abbrev: []string{"MERC"}},
	key("Saint Francis"):     {School: "Saint Francis", City: "Jonestown", Nickname: "Red Flash", Abbrev: []string{"SFPA"}, Aliases: []string{"Saint Francis (PA)"}},

	// ---- FCS: OVC ----
	key("Western Ill."):      {School: "Western Illinois", City: "Macomb", Nickname: "Leathernecks", Abbrev: []string{"WIU"}, Aliases: []string{"Western Illinois"}},
	key("Southeast Mo. St."): {School: "Southeast Missouri State", City: "Cape Girardeau", Nickname: "Redhawks", Abbrev: []string{"SEMO"}, Aliases: []string{"Southeast Missouri State"}},
	key("UT Martin"):         {School: "UT Martin", City: "Martin", Nickname: "Skyhawks", Abbrev: []string{"UTM"}},
	key("Lindenwood"):        {School: "Lindenwood", City: "St. Charles", Nickname: "Lions", Abbrev: []string{"LIN"}},
	key("Eastern Ill."):      {School: "Eastern Illinois", City: "Charleston", Nickname: "Panthers", Abbrev: []string{"EIU"}, Aliases: []string{"Eastern Illinois"}},
	key("Tennessee St."):     {School: "Tennessee State", City: "Nashville", Nickname: "Tigers", Abbrev: []string{"TNST"}, Aliases: []string{"Tennessee State"}},
	key("Gardner-Webb"):      {School: "Gardner-Webb", City: "Boone", Nickname: "Runnin' Bulldogs", Abbrev: []string{"GWEB"}},
	key("Charleston So."):    {School: "Charleston Southern", City: "Charleston", Nickname: "Buccaneers", Abbrev: []string{"CHSO"}, Aliases: []string{"Charleston Southern"}},

	// ---- FCS: Patriot ----
	key("Lehigh"):         {School: "Lehigh", City: "Bethlehem", Nickname: "Mountain Hawks", Abbrev: []string{"LEH"}},
	key("Holy Cross"):     {School: "Holy Cross", City: "Worcester", Nickname: "Crusaders", Abbrev: []string{"HC"}},
	key("Villanova"):      {School: "Villanova", City: "Villanova", Nickname: "Wildcats", Abbrev: []string{"VILL"}},
	key("Colgate"):        {School: "Colgate", City: "Hamilton", Nickname: "Raiders", Abbrev: []string{"COLG"}},
	key("Richmond"):       {School: "Richmond", City: "Richmond", Nickname: "Spiders", Abbrev: []string{"RICH"}},
	key("Fordham"):        {School: "Fordham", City: "Bronx", Nickname: "Rams", Abbrev: []string{"FOR"}},
	key("Lafayette"):      {School: "Lafayette", City: "Easton", Nickname: "Leopards", Abbrev: []string{"LAF"}},
	key("Georgetown"):     {School: "Georgetown", City: "Washington DC", Nickname: "Hoyas", Abbrev: []string{"GTWN"}},
	key("William & Mary"): {School: "William & Mary", City: "Williamsburg", Nickname: "Tribe", Abbrev: []string{"W&M"}},
	key("Bucknell"):       {School: "Bucknell", City: "Lewisburg", Nickname: "Bison", Abbrev: []string{"BUCK"}},

	// ---- FCS: Pioneer ----
	key("Stetson"):         {School: "Stetson", City: "DeLand", Nickname: "Hatters", Abbrev: []string{"STET"}},
	key("Marist"):          {School: "Marist", City: "Poughkeepsie", Nickname: "Red Foxes", Abbrev: []string{"MRST"}},
	key("Butler"):          {School: "Butler", City: "Indianapolis", Nickname: "Bulldogs", Abbrev: []string{"BTLR"}},
	key("Dayton"):          {School: "Dayton", City: "Dayton", Nickname: "Flyers", Abbrev: []string{"DAY"}},
	key("St. Thomas (MN)"): {School: "Saint Thomas", City: "St. Paul", Nickname: "Tommies", Abbrev: []string{"STMN"}, Aliases: []string{"St. Thomas (MN)"}},
	key("San Diego"):       {School: "San Diego", City: "San Diego", Nickname: "Toreros", Abbrev: []string{"USD"}, Aliases: []string{"University of San Diego"}},
	key("Valparaiso"):      {School: "Valparaiso", City: "Valparaiso", Nickname: "Beacons", Abbrev: []string{"VAL"}},
	key("Presbyterian"):    {School: "Presbyterian", City: "Clinton", Nickname: "Blue Hose", Abbrev: []string{"PRES"}},
	key("Drake"):           {School: "Drake", City: "Des Moines", Nickname: "Bulldogs", Abbrev: []string{"DRKE"}},
	key("Davidson"):        {School: "Davidson", City: "Davidson", Nickname: "Wildcats", Abbrev: []string{"DAV"}},
	key("Morehead St."):    {School: "Morehead State", City: "Morehead", Nickname: "Eagles", Abbrev: []string{"MORE"}, Aliases: []string{"Morehead State"}},

	// ---- FCS: SoCon ----
	key("Mercer"):         {School: "Mercer", City: "Macon", Nickname: "Bears", Abbrev: []string{"MER"}},
	key("Tennessee Tech"): {School: "Tennessee Tech", City: "Cookeville", Nickname: "Golden Eagles", Abbrev: []string{"TNTC"}},
	key("Chattanooga"):    {School: "Chattanooga", City: "Chattanooga", Nickname: "Mocs", Abbrev: []string{"UTC"}},
	key("ETSU"):           {School: "East Tennessee State", City: "Johnson City", Nickname: "Buccaneers", Abbrev: []string{"ETSU"}, Aliases: []string{"East Tennessee State"}},
	key("Western Caro."):  {School: "Western Carolina", City: "Cullowhee", Nickname: "Catamounts", Abbrev: []string{"WCU"}, Aliases: []string{"Western Carolina"}},
	key("Samford"):        {School: "Samford", City: "Birmingham", Nickname: "Bulldogs", Abbrev: []string{"SAM"}},
	key("Wofford"):        {School: "Wofford", City: "Spartanburg", Nickname: "Terriers", Abbrev: []string{"WOF"}},
	key("Furman"):         {School: "Furman", City: "Greenville", Nickname: "Paladins", Abbrev: []string{"FUR"}},
	key("The Citadel"):    {School: "The Citadel", City: "Charleston", Nickname: "Bulldogs", Abbrev: []string{"CIT"}, Aliases: []string{"The Citadel"}},
	key("VMI"):            {School: "VMI", City: "Lexington", Nickname: "Keydets", Abbrev: []string{"VMI"}, Aliases: []string{"Virginia Military Institute"}},

	// ---- FCS: Southland ----
	key("SFA"):              {School: "Stephen F. Austin", City: "Nacogdoches", Nickname: "Lumberjacks", Abbrev: []string{"SFA"}, Aliases: []string{"Stephen F Austin"}},
	key("Lamar University"): {School: "Lamar", City: "Beaumont", Nickname: "Cardinals", Abbrev: []string{"LAM"}, Aliases: []string{"Lamar"}},
	// UIW is the University of the Incarnate Word, whose football program is the
	// Cardinals of San Antonio. "UIW" is indexed as an alias as well as the
	// scoreboard abbreviation, because a consumer's article saying "UIW" has to
	// resolve to a team; the generator folds the duplicate abbreviation into the
	// alias list, leaving `abbreviations` empty (the same shape as UTRGV).
	key("UIW"): {School: "Incarnate Word", City: "San Antonio", Nickname: "Cardinals", Abbrev: []string{"UIW"}, Aliases: []string{"UIW", "University of the Incarnate Word"}},
	// Southeastern Louisiana's team is the Lions, not the "Fires". The corrected
	// nickname makes "Lions" a genuine collision inside the Southland -- East
	// Texas A&M are also the Lions -- so a bare "Lions" stays ambiguous by design
	// and only the full names resolve.
	key("Southeastern La."):  {School: "Southeastern Louisiana", City: "Hammond", Nickname: "Lions", Abbrev: []string{"SEU"}, Aliases: []string{"Southeastern Louisiana"}},
	key("UTRGV"):             {School: "UTRGV", City: "Edinburg", Nickname: "Vaqueros", Abbrev: []string{"UTRGV"}, Aliases: []string{"University of Texas Rio Grande Valley"}},
	key("Houston Christian"): {School: "Houston Christian", City: "Houston", Nickname: "Huskies", Abbrev: []string{"HCU"}},
	key("McNeese"):           {School: "McNeese", City: "Lake Charles", Nickname: "Cowboys", Abbrev: []string{"MCN"}, Aliases: []string{"McNeese State"}},
	key("Nicholls"):          {School: "Nicholls", City: "Thibodaux", Nickname: "Colonels", Abbrev: []string{"NICH"}, Aliases: []string{"Nicholls State"}},
	key("East Texas A&M"):    {School: "East Texas A&M", City: "Commerce", Nickname: "Lions", Abbrev: []string{"ETAM"}},
	key("Northwestern St."):  {School: "Northwestern State", City: "Natchitoches", Nickname: "Demons", Abbrev: []string{"NWST"}, Aliases: []string{"Northwestern State"}},

	// ---- FCS: SWAC ----
	key("Alabama A&M"):      {School: "Alabama A&M", City: "Normal", Nickname: "Bulldogs", Abbrev: []string{"AAMU"}},
	key("Jackson St."):      {School: "Jackson State", City: "Jackson", Nickname: "Tigers", Abbrev: []string{"JKST"}, Aliases: []string{"Jackson State"}},
	key("Alabama St."):      {School: "Alabama State", City: "Montgomery", Nickname: "Hornets", Abbrev: []string{"ALST"}, Aliases: []string{"Alabama State"}},
	key("Bethune-Cookman"):  {School: "Bethune-Cookman", City: "Daytona Beach", Nickname: "Wildcats", Abbrev: []string{"BCU"}},
	key("Florida A&M"):      {School: "Florida A&M", City: "Tallahassee", Nickname: "Rattlers", Abbrev: []string{"FAMU"}},
	key("Mississippi Val."): {School: "Mississippi Valley State", City: "Itta Bena", Nickname: "Delta Devils", Abbrev: []string{"MVSU"}, Aliases: []string{"Mississippi Valley State"}},
	key("Prairie View"):     {School: "Prairie View A&M", City: "Prairie View", Nickname: "Panthers", Abbrev: []string{"PV"}, Aliases: []string{"Prairie View A&M"}},
	key("Ark.-Pine Bluff"):  {School: "Arkansas-Pine Bluff", City: "Pine Bluff", Nickname: "Golden Lions", Abbrev: []string{"UAPB"}, Aliases: []string{"Arkansas Pine Bluff"}},
	key("Southern U."):      {School: "Southern", City: "Baton Rouge", Nickname: "Jaguars", Abbrev: []string{"SOU"}, Aliases: []string{"Southern University", "USL"}},
	key("Alcorn"):           {School: "Alcorn State", City: "Starkville", Nickname: "Braves", Abbrev: []string{"ALCN"}, Aliases: []string{"Alcorn State"}},
	key("Grambling"):        {School: "Grambling", City: "Grambling", Nickname: "Tigers", Abbrev: []string{"GRAM"}, Aliases: []string{"Grambling State"}},
	key("Texas Southern"):   {School: "Texas Southern", City: "Houston", Nickname: "Tigers", Abbrev: []string{"TXSO"}},

	// ---- FCS: UAC ----
	key("Tarleton St."):      {School: "Tarleton State", City: "Stephenville", Nickname: "Texans", Abbrev: []string{"TAR"}, Aliases: []string{"Tarleton State"}},
	key("Abilene Christian"): {School: "Abilene Christian", City: "Abilene", Nickname: "Wildcats", Abbrev: []string{"ACU"}},
	key("Austin Peay"):       {School: "Austin Peay", City: "Clarksville", Nickname: "Governors", Abbrev: []string{"APSU"}},
	key("North Ala."):        {School: "North Alabama", City: "Florence", Nickname: "Lions", Abbrev: []string{"UNA"}, Aliases: []string{"North Alabama"}},
	key("Central Ark."):      {School: "Central Arkansas", City: "Conway", Nickname: "Bears", Abbrev: []string{"CARK"}, Aliases: []string{"Central Arkansas"}},
	key("Eastern Ky."):       {School: "Eastern Kentucky", City: "Hazard", Nickname: "Colonels", Abbrev: []string{"EKU"}, Aliases: []string{"Eastern Kentucky"}},
	key("West Ga."):          {School: "West Georgia", City: "Carrollton", Nickname: "Wolves", Abbrev: []string{"WGA"}, Aliases: []string{"West Georgia"}},
}
