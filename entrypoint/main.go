package main

import (
	"errors"
	"log"
	"os"
	"os/exec"
	"syscall"
)

type exitError struct {
	code    int
	message string
}

func main() {
	log.SetFlags(0)
	log.SetPrefix("entrypoint: ")

	command := standaloneCommand()
	command.AddCommand(healthcheckCommand(), clusterCommand(), gatewayCommand(), nodeCommand(gatewaysCommand()))
	command.CompletionOptions.DisableDefaultCmd = true
	command.SilenceUsage = true

	if err := command.Execute(); err != nil {
		if exit, found := errors.AsType[exitError](err); found {
			os.Exit(exit.code)
		}

		os.Exit(1)
	}
}

func (err exitError) Error() string {
	return err.message
}

func execute(arguments []string) {
	path, err := exec.LookPath(arguments[0])
	if err == nil {
		err = syscall.Exec(path, arguments, os.Environ())
	}

	log.Fatal(err)
}
