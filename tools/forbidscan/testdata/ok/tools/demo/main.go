package main

import "os"

func main() {
	_ = os.WriteFile("report.txt", []byte("ok"), 0o644)
}
