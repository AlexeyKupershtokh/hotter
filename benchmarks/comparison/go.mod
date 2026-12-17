module github.com/maypok86/otter/v2/benchmarks/simulator/comparison

go 1.26.0

replace github.com/maypok86/otter/v2 => ../.work/otter

require (
	github.com/Yiling-J/theine-go v0.6.3 // indirect
	github.com/dgraph-io/ristretto/v2 v2.4.2 // indirect
	github.com/dgryski/go-clockpro v0.0.0-20140817124034-edc6d3eeb96e // indirect
	github.com/hashicorp/golang-lru/arc/v2 v2.0.7 // indirect
	github.com/hashicorp/golang-lru/v2 v2.0.7
	github.com/maypok86/otter/v2 v2.0.0-00010101000000-000000000000 // indirect
	github.com/scalalang2/golang-fifo/v2 v2.0.0-20231212012136-274aca942e14 // indirect
	github.com/viccon/sturdyc v1.2.0 // indirect
)

require (
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/dustin/go-humanize v1.0.1 // indirect
	github.com/klauspost/cpuid/v2 v2.0.9 // indirect
	github.com/puzpuzpuz/xsync/v4 v4.4.0 // indirect
	github.com/stretchr/testify v1.12.1 // indirect
	github.com/zeebo/xxh3 v1.0.2 // indirect
	go.yaml.in/yaml/v3 v3.0.5 // indirect
	golang.org/x/sys v0.49.0 // indirect
)

require github.com/maypok86/otter/v2/benchmarks v0.0.0

replace github.com/maypok86/otter/v2/benchmarks => ../.work/otter/benchmarks

require (
	github.com/AlexeyKupershtokh/hotter v0.0.0
	github.com/codeGROOVE-dev/fido v1.11.0
	github.com/floatdrop/evict v0.5.0
)

replace github.com/AlexeyKupershtokh/hotter => ../..
