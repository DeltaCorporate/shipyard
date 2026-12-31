package cmd

import "testing"

func TestSelectImage(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		flag, configured, deployed string
		cicd                       bool
		want                       string
	}{
		{name: "paas.yaml by default", configured: "app:1", deployed: "app:2", want: "app:1"},
		{name: "first CI/CD deployment", configured: "app:1", cicd: true, want: "app:1"},
		{name: "CI/CD keeps the running image", configured: "app:1", deployed: "app:2", cicd: true, want: "app:2"},
		{name: "CI/CD never keeps the old placeholder", configured: "app:1", deployed: "${IMAGE_TAG}", cicd: true, want: "app:1"},
		{name: "a variable in paas.yaml is refused", configured: "app:${IMAGE_TAG}", cicd: true, want: ""},
		{name: "no image at all", cicd: true, want: ""},
		{name: "--image wins", flag: "app:3", configured: "app:1", deployed: "app:2", cicd: true, want: "app:3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := selectImage(tc.flag, tc.configured, tc.deployed, tc.cicd)
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Errorf("got %q, %v, want %q", got, err, tc.want)
			}
		})
	}
}
