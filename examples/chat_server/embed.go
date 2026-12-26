package main

import _ "embed"

//go:embed index.html
var indexHTML []byte

//go:embed chat.css
var chatCSS []byte
