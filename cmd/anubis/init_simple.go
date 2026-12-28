package main

import (
	"fmt"
	"os"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// initSimpleWithPath creates simple config at specific path
func initSimpleWithPath(configPath string) {
	// Generate secure random admin password
	securePassword := os.Getenv("ANUBIS_ADMIN_PASSWORD")
	if securePassword == "" {
		securePassword = generateSecurePassword()
	} else if err := core.ValidateAdminPassword(securePassword); err != nil {
		fmt.Fprintf(os.Stderr, "❌ ANUBIS_ADMIN_PASSWORD: %v\n", err)
		os.Exit(1)
	}

	opts := ConfigOptions{
		Host:            "0.0.0.0",
		HTTPPort:        findAvailablePort(8080),
		EnableTLS:       false,
		AdminEmail:      "admin@anubis.watch",
		AdminPassword:   securePassword,
		DataDir:         getDefaultDataDir(),
		RetentionDays:   90,
		EnableDashboard: true,
		DashboardTheme:  "dark",
		LogLevel:        "info",
		LogFormat:       "json",
	}

	config := generateConfig(opts)

	if err := os.WriteFile(configPath, []byte(config), 0600); err != nil {
		fmt.Fprintf(os.Stderr, "❌ Failed to write config: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("✓ Created config: %s\n", configPath)
	fmt.Println()
	fmt.Println("Next steps:")
	fmt.Printf("  ANUBIS_CONFIG=%s anubis serve\n", configPath)
	fmt.Println("     OR")
	fmt.Println("  anubis serve   (if in same directory)")
	fmt.Println()
	fmt.Printf("Dashboard: http://localhost:%d\n", opts.HTTPPort)
	fmt.Printf("Login: admin@anubis.watch / %s\n", securePassword)
	fmt.Println()
	fmt.Println("⚠️  IMPORTANT: Save this password! It will not be shown again.")
}
