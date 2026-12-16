package fetch

import "net/http"

func probe(url string) (*http.Response, error) {
	return http.Get(url)
}
