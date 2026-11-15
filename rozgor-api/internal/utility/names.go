package utility

// serviceNames is the dictionary of standard service names by kind, per
// locale (only "uz" for now; uz-Cyrl and ru are added as sibling maps).
// Orthography: oʻ/gʻ use U+02BB, the tutuq belgisi is U+02BC.
var serviceNames = map[string]map[string]string{
	"uz": {
		"electricity": "Elektr",
		"gas":         "Gaz",
		"cold_water":  "Sovuq suv",
		"hot_water":   "Issiq suv",
		"heating":     "Isitish",
		"waste":       "Chiqindi",
		"internet":    "Internet",
		"phone":       "Telefon",
		"tv":          "Televideniye",
		"maintenance": "Uy-joy xizmati",
		"tax":         "Soliq",
		"other":       "Boshqa xizmat",
	},
}

// DefaultServiceName is the standard name of a service of kind (stored
// once, when the service is created without a name).
func DefaultServiceName(kind string) string {
	if n, ok := serviceNames["uz"][kind]; ok {
		return n
	}
	return serviceNames["uz"]["other"]
}
