package server

import (
	"golang.org/x/text/language"
	"net/http"
)

var languages = language.NewMatcher([]language.Tag{language.English, language.Serbian})
var serbian = map[string]string{
	"the server encountered a problem and could not process your request":   "Server nije mogao da obradi zahtev.",
	"the requested resource could not be found":                             "Traženi podatak nije pronađen.",
	"unable to update the record due to an edit conflict, please try again": "Podatak je u međuvremenu izmenjen. Pokušajte ponovo.",
	"rate limit exceeded":                                                              "Previše zahteva. Pokušajte kasnije.",
	"invalid authentication credentials":                                               "Pogrešni podaci za prijavu.",
	"invalid or missing authentication token":                                          "Token za prijavu nedostaje ili nije važeći.",
	"you must be authenticated to access this resource":                                "Prijavite se da biste pristupili ovom sadržaju.",
	"your user account must be activated to access this resource":                      "Aktivirajte nalog da biste pristupili ovom sadržaju.",
	"your user account doesn't have the necessary permissions to access this resource": "Nemate dozvolu za pristup ovom sadržaju.",
	"session revoked":            "Sesija je opozvana.",
	"account updated":            "Nalog je ažuriran.",
	"role updated":               "Uloga je ažurirana.",
	"queued":                     "Zahtev čeka obradu.",
	"received":                   "Zahtev je primljen.",
	"revoked":                    "Ključ je opozvan.",
	"movie successfully deleted": "Film je obrisan.",
	"saved":                      "Sačuvano.",
	"linked":                     "Nalog je povezan.",
	"updated":                    "Podaci su ažurirani.",
	"email request processed":    "Zahtev za promenu email adrese je obrađen.",
	"If eligible, you will receive an email with instructions.": "Ako ispunjavate uslove, dobićete email sa uputstvima.",
	"your password was successfully reset":                      "Lozinka je promenjena.",
	"plan quota reached":                                        "Dostigli ste ograničenje plana.",
	"must be provided":                                          "Obavezno polje.",
	"invalid sort value":                                        "Nevažeći redosled.",
	"must be an integer value":                                  "Unesite ceo broj.",
}

func localize(w http.ResponseWriter, r *http.Request, message any) any {
	w.Header().Add("Vary", "Accept-Language")
	tags, _, _ := language.ParseAcceptLanguage(r.Header.Get("Accept-Language"))
	_, index, _ := languages.Match(tags...)
	if index != 1 {
		return message
	}
	translate := func(s string) string {
		if v, ok := serbian[s]; ok {
			w.Header().Set("Content-Language", "sr-Latn")
			return v
		}
		return s
	}
	switch v := message.(type) {
	case string:
		return translate(v)
	case map[string]string:
		out := make(map[string]string, len(v))
		for k, value := range v {
			out[k] = translate(value)
		}
		return out
	}
	return message
}
