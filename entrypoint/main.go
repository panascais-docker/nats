package main

import (
	"log"
	"os"
	"os/exec"
	"syscall"
)

func main() {
	log.SetFlags(0)
	log.SetPrefix("entrypoint: ")

	command := standaloneCommand()
	command.AddCommand(healthcheckCommand(), clusterCommand(), gatewayCommand())
	command.CompletionOptions.DisableDefaultCmd = true
	command.SilenceUsage = true

	if command.Execute() != nil {
		os.Exit(1)
	}
}

func execute(arguments []string) {
	path, err := exec.LookPath(arguments[0])
	if err == nil {
		err = syscall.Exec(path, arguments, os.Environ())
	}

	log.Fatal(err)
}
