package zanao

import "testing"

func TestAppMakeSign(t *testing.T) {
	const (
		nd = "12345678901234567890"
		td = "1700000000"
	)
	cases := []struct {
		name string
		data map[string]string
		want string
	}{
		{
			name: "login",
			data: map[string]string{"username": "13800000000", "password": "123456"},
			want: "B97B0AB835202572E1DBC76D1EDE7F33",
		},
		{
			name: "login2",
			data: map[string]string{"username": "19876543210", "password": "p@ssword"},
			want: "C76EEDFCCDF3EA9050440F4A7A5E82F2",
		},
		{
			name: "empty",
			data: map[string]string{},
			want: "43E06612A87A7FFF77DB272A6BED180C",
		},
	}
	for _, tc := range cases {
		if got := appMakeSign(tc.data, nd, td); got != tc.want {
			t.Errorf("%s: appMakeSign = %s, want %s", tc.name, got, tc.want)
		}
	}
}
