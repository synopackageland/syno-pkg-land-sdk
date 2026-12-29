package idgateway

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func loginLocation(app, resume string) string {
	param, _ := json.Marshal(map[string]string{"ssoResume": resume})
	return "/?" + url.Values{"launchApp": {"SYNO.SDS." + app + ".Instance"}, "launchParam": {string(param)}}.Encode()
}

type appBrand struct{ name, icon string }

// Only local package metadata is read, once at startup. The image is inlined
// so the signed-out failure page never fetches a protected App/DSM asset.
func readAppBrand(root, pkg string) appBrand {
	brand := appBrand{name: pkg}
	if !namePattern.MatchString(pkg) {
		return brand
	}
	base := filepath.Join(root, pkg)
	if f, err := os.Open(filepath.Join(base, "INFO")); err == nil {
		scanner := bufio.NewScanner(io.LimitReader(f, 64<<10))
		for scanner.Scan() {
			key, value, ok := strings.Cut(scanner.Text(), "=")
			if ok && key == "displayname" {
				brand.name = strings.Trim(value, `"`)
				break
			}
		}
		f.Close()
	}
	icons, _ := filepath.Glob(filepath.Join(base, "target", "ui", "images", "app_*_72.png"))
	if len(icons) != 0 {
		if f, err := os.Open(icons[0]); err == nil {
			raw, err := io.ReadAll(io.LimitReader(f, (512<<10)+1))
			f.Close()
			if err == nil && len(raw) <= 512<<10 && len(raw) >= 8 && string(raw[:8]) == "\x89PNG\r\n\x1a\n" {
				brand.icon = "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
			}
		}
	}
	return brand
}
