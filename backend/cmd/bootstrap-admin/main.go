package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/vniro/web-mvp/backend/internal/database"
	"github.com/vniro/web-mvp/backend/internal/service"
)

func main() {
	login := flag.String("login", "", "administrator login")
	name := flag.String("name", "", "administrator full name")
	department := flag.Int("department-id", 0, "administrator department ID")
	flag.Parse()
	if *department < 1 || *department > 2147483647 {
		fmt.Fprintln(os.Stderr, "a valid department ID is required")
		os.Exit(1)
	}
	password, err := bufio.NewReader(io.LimitReader(os.Stdin, 74)).ReadString('\n')
	if err != nil && err != io.EOF {
		fmt.Fprintln(os.Stderr, "cannot read password")
		os.Exit(1)
	}
	password = strings.TrimSuffix(strings.TrimSuffix(password, "\n"), "\r")
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		fmt.Fprintln(os.Stderr, "DATABASE_URL is required")
		os.Exit(1)
	}
	ctx := context.Background()
	db, err := database.NewPool(ctx, databaseURL)
	if err == nil {
		defer db.Close()
		err = service.BootstrapFirstAdmin(ctx, db, *login, *name, int32(*department), password)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "administrator not created:", err)
		os.Exit(1)
	}
	fmt.Println("administrator created")
}
