package cmd

import (
	"errors"
	"log"
	"net/url"
	"os"

	"github.com/shipyard/cli/pkg/k8s"
	"github.com/shipyard/cli/pkg/manifests"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
)

const (
	exitError      = 1
	exitConfig     = 2 // paas.yaml has to change
	exitConnection = 3 // the cluster does not answer, or does not know this account
)

// configError is a problem of paas.yaml.
type configError struct{ error }

func (e configError) Unwrap() error { return e.error }

// ExitCode tells pipelines what kind of error it is.
func ExitCode(err error) int {
	var config configError
	var connection *k8s.ConnectionError
	var request *url.Error
	switch {
	case errors.As(err, &config):
		return exitConfig
	case errors.As(err, &connection), errors.As(err, &request), k8serrors.IsUnauthorized(err):
		return exitConnection
	}
	return exitError
}

// fail ends a command. Pipelines read the exit code.
func fail(what string, err error) {
	log.Printf("%s: %v", what, err)
	os.Exit(ExitCode(err))
}

// loadConfig reads paas.yaml without checking all of it.
func loadConfig(file string) (*manifests.Config, error) {
	config, err := manifests.LoadConfig(file)
	if err != nil {
		return nil, configError{err}
	}
	return config, nil
}
