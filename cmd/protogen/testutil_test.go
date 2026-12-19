package main

import "os"

func dirEntries(dir string) ([]string, error) {
	des, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, de := range des {
		out = append(out, de.Name())
	}
	return out, nil
}

func readFileBytes(p string) ([]byte, error) { return os.ReadFile(p) }
