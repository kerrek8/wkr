// Package main bootstraps the first administrator.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/vniro/web-mvp/backend/internal/database"
	"github.com/vniro/web-mvp/backend/internal/service"
)

func main() {
	os.Exit(run())
}

func run() int {
	login := flag.String("login", "", "administrator login")
	name := flag.String("name", "", "administrator full name")
	department := flag.String("department-id", "0", "administrator department ID")
	flag.Parse()
	departmentID, err := strconv.ParseInt(*department, 10, 32)
	if err != nil || departmentID < 1 || departmentID > math.MaxInt32 {
		fmt.Fprintln(os.Stderr, "a valid department ID is required")
		return 1
	}
	password := os.Getenv("BOOTSTRAP_ADMIN_PASSWORD")
	if password == "" {
		password, err = bufio.NewReader(io.LimitReader(os.Stdin, 74)).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			fmt.Fprintln(os.Stderr, "cannot read password")
			return 1
		}
		password = strings.TrimSuffix(strings.TrimSuffix(password, "\n"), "\r")
	}
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		fmt.Fprintln(os.Stderr, "DATABASE_URL is required")
		return 1
	}
	ctx := context.Background()
	db, err := database.NewPool(ctx, databaseURL)
	if err == nil {
		defer db.Close()
		err = service.BootstrapFirstAdmin(ctx, db, *login, *name, int32(departmentID), password)
	}
	if errors.Is(err, service.ErrBootstrapNotEmpty) {
		fmt.Println("administrator already initialized")
		return 0
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "administrator not created:", err)
		return 1
	}
	fmt.Println("administrator created")
	return 0
}
