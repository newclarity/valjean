module github.com/newclarity/valjean

go 1.27.0

require (
	github.com/JohannesKaufmann/html-to-markdown/v2 v2.5.2
	github.com/hashicorp/go-hclog v1.6.3
	github.com/hashicorp/go-plugin v1.8.0
	github.com/mikeschinkel/go-cfgstore v0.5.0
	github.com/mikeschinkel/go-cliutil v0.7.0
	github.com/mikeschinkel/go-dt v0.7.2
	github.com/mikeschinkel/go-dt/appinfo v0.4.0
	github.com/newclarity/valjean-ext v0.0.0
	google.golang.org/grpc v1.86.0
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/JohannesKaufmann/dom v0.3.1 // indirect
	github.com/fatih/color v1.13.0 // indirect
	github.com/golang/protobuf v1.5.4 // indirect
	github.com/hashicorp/yamux v0.1.2 // indirect
	github.com/mattn/go-colorable v0.1.12 // indirect
	github.com/mattn/go-isatty v0.0.22 // indirect
	github.com/mikeschinkel/go-dt/dtx v0.3.0 // indirect
	github.com/mikeschinkel/go-logutil v0.2.1 // indirect
	github.com/oklog/run v1.1.0 // indirect
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/term v0.49.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20260921155816-b14227669459 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
)

// Superseded. Use v0.1.2 or later.
retract [v0.1.0, v0.1.1]

replace github.com/newclarity/valjean-ext => ../valjean-ext
