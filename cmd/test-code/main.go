package main

import (
	"fmt"
	"os"
	"time"
)

func main() {
	now := time.Now()
	fmt.Println(now)
	fmt.Println(&now)
	fmt.Fprintln(os.Stdout, now)
}
