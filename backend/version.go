package main

import "strings"

var version = "0.0.3"
var commit = "development"

func acceptsGzip(header string) bool {
	for _, encoding := range strings.Split(header, ",") {
		parts := strings.Split(strings.TrimSpace(encoding), ";")
		if parts[0] != "gzip" {
			continue
		}
		allowed := true
		for _, parameter := range parts[1:] {
			if strings.TrimSpace(parameter) == "q=0" || strings.TrimSpace(parameter) == "q=0.0" {
				allowed = false
			}
		}
		if allowed {
			return true
		}
	}
	return false
}
