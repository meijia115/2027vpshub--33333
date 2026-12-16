package dae

import "net/http"

func download(url string) (*http.Response, error) {
	if url == "" {
		return http.DefaultClient.Get("https://example.com/")
	}
	return http.Get(url)
}
