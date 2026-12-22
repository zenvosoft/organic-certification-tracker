// Command organic-certification-tracker keeps supplier certificates, field
// records and the mass balance of organic goods.
package main

import (
	"log"
	"os"
	"path/filepath"

	"zenvosoft.com/organic-certification-tracker/internal/domain"
	"zenvosoft.com/organic-certification-tracker/internal/handlers"
	"zenvosoft.com/organic-certification-tracker/internal/platform/auth"
	"zenvosoft.com/organic-certification-tracker/internal/platform/web"
	"zenvosoft.com/organic-certification-tracker/ui"
)

func main() {
	app, err := web.New(web.Config{
		Name:    "Organic Certification Tracker",
		Tagline: "Keep supplier certificates and field records",
		Accent:  "#4d6b0f",
		Port:    8095,
		RoleNames: map[string]string{
			auth.Viewer:     "Viewer",
			auth.Operator:   "Farm, purchasing and production",
			auth.Supervisor: "Organic manager",
		},
		Nav: []web.NavItem{
			{Label: "Overview", Path: "/dashboard", Role: auth.Viewer},
			{Label: "Farms and suppliers", Path: "/operators", Role: auth.Viewer},
			{Label: "Certificates", Path: "/certificates", Role: auth.Viewer},
			{Label: "Fields", Path: "/fields", Role: auth.Viewer},
			{Label: "Crops and yields", Path: "/yields", Role: auth.Viewer},
			{Label: "Lots", Path: "/lots", Role: auth.Viewer},
			{Label: "Sales", Path: "/sales", Role: auth.Viewer},
			{Label: "Mass balance", Path: "/balance", Role: auth.Viewer},
			{Label: "Inspections", Path: "/inspections", Role: auth.Viewer},
			{Label: "Crops and products", Path: "/products", Role: auth.Viewer},
			{Label: "Inputs", Path: "/inputs", Role: auth.Viewer},
			{Label: "Standards", Path: "/standards", Role: auth.Viewer},
			{Label: "Rules", Path: "/settings", Role: auth.Supervisor},
		},
		Templates: ui.Templates,
		Static:    ui.Static,
	})
	if err != nil {
		log.Fatal(err)
	}
	data := os.Getenv("DATA_DIR")
	if data == "" {
		data = "data"
	}
	svc := domain.New(app.DB, app.Audit, filepath.Join(data, "files"))
	handlers.Register(app, svc)
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
