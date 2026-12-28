package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"golang.org/x/crypto/bcrypt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8090", "HTTP listen address")
	data := flag.String("data", "./data", "Persistent database and key directory")
	site := flag.String("site", "../public", "Quartz build output")
	origin := flag.String("origin", "https://obsidian.0222999.xyz", "Exact public origin")
	dev := flag.Bool("dev", false, "Local HTTP cookies and static serving; loopback only")
	container := flag.Bool("container", false, "Allow container listener with host network publishing restricted by Compose")
	setPassword := flag.Bool("set-password", false, "Read admin password from stdin and exit")
	flag.Parse()
	host, _, err := net.SplitHostPort(*listen)
	parsedOrigin, originErr := url.Parse(*origin)
	if err != nil || (!net.ParseIP(host).IsLoopback() && !*container) || originErr != nil || parsedOrigin.Host == "" || parsedOrigin.Path != "" || parsedOrigin.RawQuery != "" || parsedOrigin.Fragment != "" || parsedOrigin.User != nil || (!*dev && parsedOrigin.Scheme != "https") {
		log.Fatal("Use a loopback listener and an exact HTTPS public origin")
	}
	if *dev && (!strings.HasPrefix(*listen, "127.0.0.1:") || !strings.HasPrefix(*origin, "http://localhost:")) {
		log.Fatal("Development mode requires a loopback listener and localhost origin")
	}
	store, err := openStore(*data)
	if err != nil {
		log.Fatal(err)
	}
	defer store.db.Close()
	if *setPassword {
		password, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && len(password) == 0 {
			log.Fatal("Password must be supplied on stdin")
		}
		password = strings.TrimRight(password, "\r\n")
		if len(password) < 12 || len(password) > 72 {
			log.Fatal("Password must contain 12 to 72 bytes")
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
		if err != nil {
			log.Fatal("Password hashing failed")
		}
		if err = store.setPassword(string(hash)); err != nil {
			log.Fatal(err)
		}
		fmt.Println("Admin password updated; existing sessions revoked")
		return
	}
	if _, err := store.password(); err != nil {
		log.Fatal("Initialize admin password with --set-password before starting")
	}
	sitePath, err := filepath.Abs(*site)
	if err != nil {
		log.Fatal(err)
	}
	app := newApp(store, sitePath, *origin, *dev)
	if *container {
		app.trustProxy = true
	}
	server := &http.Server{Addr: *listen, Handler: app.routes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_ = store.cleanup(app.now().Unix())
			}
		}
	}()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	log.Printf("Quartz backend listening on %s", *listen)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
