// Command reset-password updates a user's password in the Sovereign database.
// Usage: go run ./cmd/reset-password -db data/db/sovereign.db -user labtest -pass newpassword
//
//	go run ./cmd/reset-password -dsn "host=..." -user labtest -pass newpassword
//
// Prefer -pass-stdin (or FORGEC2_RESET_PASS env) over -pass: argv is visible
// in process listings and shell history.
package main

import (
	"database/sql"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"

	_ "github.com/glebarez/go-sqlite"
	_ "github.com/lib/pq"
	"golang.org/x/crypto/bcrypt"
)

// default policy mirrors config.example.yaml password_policy (min 8 + upper/lower/digit).
func checkPasswordPolicy(password string) error {
	const minLen = 8
	if len(password) < minLen {
		return fmt.Errorf("password must be at least %d characters", minLen)
	}
	var hasUpper, hasLower, hasDigit bool
	for _, ch := range password {
		switch {
		case unicode.IsUpper(ch):
			hasUpper = true
		case unicode.IsLower(ch):
			hasLower = true
		case unicode.IsDigit(ch):
			hasDigit = true
		}
	}
	if !hasUpper {
		return fmt.Errorf("password must contain at least one uppercase letter")
	}
	if !hasLower {
		return fmt.Errorf("password must contain at least one lowercase letter")
	}
	if !hasDigit {
		return fmt.Errorf("password must contain at least one digit")
	}
	return nil
}

func main() {
	dbPath := flag.String("db", strings.Join([]string{"data", "db", "sovereign.db"}, string(os.PathSeparator)), "SQLite database file")
	dsn := flag.String("dsn", "", "PostgreSQL connection string (when set, PostgreSQL is used instead of -db)")
	username := flag.String("user", "", "username to reset password for (required)")
	password := flag.String("pass", "", "new password (required unless -pass-stdin)")
	passStdin := flag.Bool("pass-stdin", false, "read new password from stdin (avoids argv exposure)")
	force := flag.Bool("force", false, "skip the complexity policy (the project default credentials admin/admin need this; use only for a deliberate first-boot reset)")
	flag.Parse()

	pass := *password
	if *passStdin {
		data, err := io.ReadAll(io.LimitReader(os.Stdin, 1024))
		if err != nil {
			fmt.Fprintf(os.Stderr, "read password from stdin: %v\n", err)
			os.Exit(1)
		}
		pass = strings.TrimSpace(string(data))
	} else if pass == "" {
		if env := strings.TrimSpace(os.Getenv("FORGEC2_RESET_PASS")); env != "" {
			pass = env
		}
	}

	if *username == "" || pass == "" {
		fmt.Fprintf(os.Stderr, "Usage: reset-password (-db <path> | -dsn <dsn>) -user <username> (-pass <password> | -pass-stdin)\n")
		flag.PrintDefaults()
		os.Exit(1)
	}

	if err := checkPasswordPolicy(pass); err != nil {
		if !*force {
			fmt.Fprintf(os.Stderr, "password policy: %v\n", err)
			fmt.Fprintf(os.Stderr, "(pass -force to set the project default credentials admin/admin deliberately)\n")
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "password policy bypassed by -force: %v\n", err)
	}

	driver, target := "sqlite", *dbPath
	if *dsn != "" {
		driver, target = "postgres", *dsn
	} else if _, statErr := os.Stat(*dbPath); statErr != nil {
		fmt.Fprintf(os.Stderr, "db not found: %s\n", *dbPath)
		os.Exit(1)
	}
	db, err := sql.Open(driver, target)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open db: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		fmt.Fprintf(os.Stderr, "ping db: %v\n", err)
		os.Exit(1)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.DefaultCost)
	if err != nil {
		fmt.Fprintf(os.Stderr, "bcrypt hash failed: %v\n", err)
		os.Exit(1)
	}

	res, err := db.Exec(`UPDATE "users" SET password_hash = ? WHERE username = ?`, string(hash), *username)
	if err != nil {
		fmt.Fprintf(os.Stderr, "update failed: %v\n", err)
		os.Exit(1)
	}

	rows, err := res.RowsAffected()
	if err != nil {
		fmt.Fprintf(os.Stderr, "rows affected: %v\n", err)
		os.Exit(1)
	}
	if rows == 0 {
		fmt.Fprintf(os.Stderr, "user not found: %s\n", *username)
		os.Exit(1)
	}

	fmt.Printf("Password updated for user: %s (rows affected: %d)\n", *username, rows)
}
