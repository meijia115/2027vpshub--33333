package config

import "io/ioutil"

func write(p string) error {
	return ioutil.WriteFile(p, nil, 0o600)
}
