package webstats

import (
	"testing"

	"github.com/mixdive/mixdive/models"
)

// TestParseTech pins the User-Agent derivation, including the native
// app rules: a browser only from a browser's user agent, and the app's
// platform supplying the OS and device type a native HTTP client leaves
// out.
func TestParseTech(t *testing.T) {
	cases := []struct {
		name     string
		ua       string
		platform models.Platform
		want     techDims
	}{
		{
			name: "desktop chrome", platform: models.PlatformWeb,
			ua:   "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.6478.127 Safari/537.36",
			want: techDims{os: "Windows", osVersion: "Windows 10.0", browser: "Chrome", browserVersion: "Chrome 126", deviceType: "desktop"},
		},
		{
			name: "iphone safari on a web key", platform: models.PlatformWeb,
			ua:   "Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1",
			want: techDims{os: "iOS", osVersion: "iOS 17.5", browser: "Safari", browserVersion: "Safari 17", deviceType: "mobile"},
		},
		{
			name: "ios app over CFNetwork", platform: models.PlatformIOS,
			ua:   "Acme/123 CFNetwork/1494.0.7 Darwin/23.4.0",
			want: techDims{os: "iOS", deviceType: "mobile"},
		},
		{
			name: "ios app stating its version", platform: models.PlatformIOS,
			ua:   "Acme/4.2 (com.acme.app; build:123; iOS 17.5.1) Alamofire/5.8.0",
			want: techDims{os: "iOS", osVersion: "iOS 17.5", deviceType: "mobile"},
		},
		{
			name: "android app over okhttp", platform: models.PlatformAndroid,
			ua:   "okhttp/4.12.0",
			want: techDims{os: "Android", deviceType: "mobile"},
		},
		{
			name: "android app over Dalvik keeps the parsed OS", platform: models.PlatformAndroid,
			ua:   "Dalvik/2.1.0 (Linux; U; Android 14; Pixel 8 Build/AP1A.240305.019)",
			want: techDims{os: "Android", osVersion: "Android 14", deviceType: "mobile"},
		},
		{
			name: "flutter app on an ios key", platform: models.PlatformIOS,
			ua:   "Dart/3.2 (dart:io)",
			want: techDims{os: "iOS", deviceType: "mobile"},
		},
		{
			name: "ios app with no user agent", platform: models.PlatformIOS,
			ua:   "",
			want: techDims{os: "iOS", deviceType: "mobile"},
		},
		{
			name: "curl on a web key names no browser", platform: models.PlatformWeb,
			ua:   "curl/8.6.0",
			want: techDims{deviceType: "other"},
		},
		{
			name: "backend library names no browser and no OS", platform: models.PlatformBackend,
			ua:   "Go-http-client/1.1",
			want: techDims{deviceType: "other"},
		},
		{
			name: "web key with no user agent stays empty", platform: models.PlatformWeb,
			ua:   "",
			want: techDims{},
		},
		{
			name: "bot stays a bot under an app key", platform: models.PlatformAndroid,
			ua:   "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)",
			want: techDims{browser: "Googlebot", browserVersion: "Googlebot 2", deviceType: "bot"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseTech(tc.ua, tc.platform); got != tc.want {
				t.Errorf("parseTech(%q, %s)\n got %+v\nwant %+v", tc.ua, tc.platform, got, tc.want)
			}
		})
	}
}
