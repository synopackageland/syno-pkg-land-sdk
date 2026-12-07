// Package ingresspath checks a daemon ingress base path. The identity gateway
// and the API descriptor validator share it so both accept the same paths.
package ingresspath

import (
	"errors"
	"regexp"
	"strings"
)

// reserved includes DSM's native routes and package portal defaults.
// Installation also checks the NAS inventory; this list alone cannot establish availability.
var reserved = map[string]bool{
	"dsfile": true, "indexdb": true, "mobile": true, "oauth": true, "scripts": true,
	"sharing": true, "ssdp": true, "synosdsjslib": true, "synohdpack": true,
	"webapi": true, "webman": true, "calendar": true, "chatplus": true,
	"contacts": true, "drive": true, "file": true, "photo": true, "sso": true,
	"synologymeet": true, "synopkgland": true,
}
var custom = regexp.MustCompile(`^/(?:[a-z0-9]+(?:-[a-z0-9]+)*/)+$`)

// Problem reports why prefix is not a valid ingress base path for pkg: the
// default /synopkgland/<pkg>/ or an unreserved lowercase custom path.
func Problem(pkg, prefix string) error {
	if prefix == "/synopkgland/"+pkg+"/" {
		return nil
	}
	if len(prefix) > 255 || !custom.MatchString(prefix) {
		return errors.New("ingress_path requires /synopkgland/<exact-package-ID>/ or an unreserved lowercase path with leading and trailing slashes; / is unsupported")
	}
	for _, segment := range strings.Split(prefix, "/") {
		if len(segment) > 64 {
			return errors.New("ingress_path segments must be at most 64 characters")
		}
	}
	if reserved[strings.Split(prefix, "/")[1]] {
		return errors.New("ingress_path is reserved by DSM; select an unreserved path")
	}
	return nil
}
