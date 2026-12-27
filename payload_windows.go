//go:build installer

package main

import _ "embed"

//go:embed payload.tar.zst
var payloadData []byte

func init() { payload = payloadData }

func setupExif() error { return nil }
