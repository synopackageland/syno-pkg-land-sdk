package main

import "testing"

// Only the package's own ingress socket is prepared; other paths, such as
// the former shared /tmp socket, stop the start.
func TestPrepareIngressNamesThePackageSocket(t *testing.T) {
	c := &controller{config: config{Package: "SampleApp"}}
	if err := c.prepareIngress(); err != nil {
		t.Fatalf("no ingress: %v", err)
	}
	for _, socket := range []string{"/tmp/synopkgland-ingress-SampleApp.sock", "/var/packages/OtherApp/var/ingress/ingress.sock", "/var/packages/SampleApp/var/run/ingress.sock"} {
		c.Env = map[string]string{ingressSocketEnv: socket}
		if err := c.prepareIngress(); err == nil {
			t.Errorf("accepted %s", socket)
		}
	}
}
