package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"time"

	"github.com/dboycht/pppoe-hotspot/internal/wizard"
)

func runWizard(args []string) int {
	flags := flag.NewFlagSet("pppoe-wizard", flag.ContinueOnError)
	noOpen := flags.Bool("no-open", false, "print the local address without opening a browser")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	}
	if flags.NArg() > 0 {
		showMessage("Unexpected arguments. Start without arguments to open the wizard.")
		return 2
	}
	if err := launch(*noOpen); err != nil {
		showMessage("Could not start the local PPPoE Hotspot wizard.")
		return 1
	}
	return 0
}

func launch(noOpen bool) error {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer listener.Close()

	ctx, stopSignal := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stopSignal()
	quit := make(chan struct{})
	stop := sync.OnceFunc(func() { close(quit) })
	app, err := wizard.New(listener.Addr().String(), captureReport, stop)
	if err != nil {
		return err
	}
	server := &http.Server{
		Handler: app, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second,
		WriteTimeout: 90 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10,
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()

	if noOpen {
		fmt.Println(app.URL())
	} else if err := openBrowser(app.URL()); err != nil {
		showMessage("Open this local address in a browser:\n\n" + app.URL())
	}

	select {
	case err = <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-quit:
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdown); errors.Is(err, context.DeadlineExceeded) {
		return server.Close()
	} else {
		return err
	}
}
