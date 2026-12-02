package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"syscall"
)

func main() {
	switch os.Args[1] {
	case "report":
		cwd, err := os.Getwd()
		if err != nil {
			os.Exit(98)
		}
		input, err := io.ReadAll(os.Stdin)
		if err != nil {
			os.Exit(98)
		}
		if err := json.NewEncoder(os.Stdout).Encode(struct {
			Cwd   string
			Args  []string
			Env   []string
			Input string
		}{cwd, os.Args[2:], os.Environ(), string(input)}); err != nil {
			os.Exit(98)
		}
		fmt.Fprintln(os.Stderr, "child stderr")
	case "exit":
		code, err := strconv.Atoi(os.Args[2])
		if err != nil {
			os.Exit(98)
		}
		os.Exit(code)
	case "signal":
		if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
			os.Exit(98)
		}
		select {}
	case "trap":
		signals := make(chan os.Signal, 2)
		signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
		defer signal.Stop(signals)
		group, err := syscall.Getpgid(0)
		if err != nil {
			os.Exit(98)
		}
		fmt.Printf("ready %d %d\n", os.Getpid(), group)
		for sig := range signals {
			fmt.Printf("signal %d\n", sig.(syscall.Signal))
			if os.Args[2] == "exit" {
				os.Exit(23)
			}
		}
	default:
		os.Exit(98)
	}
}
