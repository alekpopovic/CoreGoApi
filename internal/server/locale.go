package server

import (
	"golang.org/x/text/language"
	"net/http"
)

var languages = language.NewMatcher([]language.Tag{language.English, language.Serbian})
var serbian = map[string]string{
	"must be 26 bytes long":                         "Dužina mora biti 26 bajtova.",
	"must be a maximum of 10 million":               "Najveća vrednost je 10 miliona.",
	"must be a maximum of 100":                      "Najveća vrednost je 100.",
	"must be a valid email address":                 "Unesite ispravnu email adresu.",
	"must be at least 8 bytes long":                 "Unesite najmanje 8 bajtova.",
	"must be greater than 1888":                     "Godina mora biti posle 1888.",
	"must be greater than zero":                     "Vrednost mora biti veća od nule.",
	"must contain at least 1 genre":                 "Izaberite najmanje jedan žanr.",
	"must not be in the future":                     "Godina ne može biti u budućnosti.",
	"must not be more than 500 bytes long":          "Dozvoljeno je najviše 500 bajtova.",
	"must not be more than 72 bytes long":           "Dozvoljena su najviše 72 bajta.",
	"must not contain duplicate values":             "Vrednosti se ne smeju ponavljati.",
	"must not contain more than 5 genres":           "Izaberite najviše pet žanrova.",
	"requires a nonnegative ID, sort=id and page=1": "ID mora biti nenegativan uz sort=id i page=1.",
	"invalid cursor":                                "Nevažeća oznaka stranice.",
	"unsafe upload":                                 "Datoteka nije bezbedna.",
	"scanner unavailable":                           "Provera datoteke je nedostupna.",
	"rate limiter unavailable":                      "Kontrola broja zahteva je nedostupna.",
	"invalid signature":                             "Nevažeći potpis.",
	"future until required":                         "Unesite vreme isteka u budućnosti.",
	"invalid feature":                               "Nevažeća funkcija.",
	"invalid label":                                 "Nevažeća oznaka.",
	"invalid organization":                          "Nevažeća organizacija.",
	"invalid part":                                  "Nevažeći broj dela.",
	"invalid scope":                                 "Nevažeći opseg dozvola.",
	"plan required":                                 "Izaberite plan.",
	"unsupported push endpoint":                     "Adresa za obaveštenja nije podržana.",
	"sandbox unavailable":                           "Testni servis za naplatu je nedostupan.",
	"MFA is not configured":                         "Višefaktorska prijava nije podešena.",
	"expected PNG, JPEG or PDF":                     "Izaberite PNG, JPEG ili PDF.",
	"invalid state":                                 "Nevažeće stanje.",
	"invalid upload or over 5 MiB":                  "Datoteka je neispravna ili veća od 5 MiB.",
	"sandbox checkout unavailable":                  "Testno plaćanje je nedostupno.",
	"stale movie version":                           "Podaci o filmu su zastareli.",
	"invalid permissions":                           "Nevažeće dozvole.",
	"key too long":                                  "Ključ je predugačak.",
	"name and permissions required":                 "Unesite naziv i dozvole.",
	"unsupported plan or coupon":                    "Plan ili kupon nije podržan.",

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
