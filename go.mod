module kontor

go 1.27.5

require (
	github.com/coreos/go-oidc/v3 v3.22.0
	github.com/fsnotify/fsnotify v1.10.1
	github.com/ncruces/go-sqlite3 v0.38.2
	go.senan.xyz/natcmp v0.1.2
	go.senan.xyz/taglib v0.15.1
	go.senan.xyz/wrtag v0.34.1-0.20261215120044-dca13454de3b
	golang.org/x/crypto v0.62.0
	golang.org/x/image v0.49.0
	golang.org/x/oauth2 v0.38.0
	golang.org/x/sys v0.51.0
	golang.org/x/term v0.49.0
	golang.org/x/text v0.45.0
	golang.org/x/time v0.16.0
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/KarpelesLab/reflink v1.0.2 // indirect
	github.com/andybalholm/cascadia v1.3.5 // indirect
	github.com/araddon/dateparse v0.0.0-20210429162001-6b43995a97de // indirect
	github.com/argusdusty/treelock v0.0.0-20180405040243-bde644eb4b53 // indirect
	github.com/go-jose/go-jose/v4 v4.1.9 // indirect
	github.com/goccy/go-yaml v1.19.2 // indirect
	github.com/google/shlex v0.0.0-20191202100458-e7afc7fbc510 // indirect
	github.com/gosimple/unidecode v1.0.1 // indirect
	github.com/ncruces/go-sqlite3-wasm/v6 v6.7.35401 // indirect
	github.com/ncruces/julianday v1.0.0 // indirect
	github.com/sergi/go-diff v1.4.5 // indirect
	github.com/tetratelabs/wazero v1.12.0 // indirect
	golang.org/x/net v0.65.0 // indirect
)

replace go.senan.xyz/wrtag => github.com/shrippen/wrtag v0.34.1-0.20261228083816-d1901f0149f3

replace go.senan.xyz/taglib => github.com/shrippen/go-taglib v0.15.2-0.20261229153100-a6b7062dc4e3
