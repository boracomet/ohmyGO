package audit

import (
	"path/filepath"
)

// SARIF types: the subset of SARIF 2.1.0 that GitHub code scanning reads.
type (
	// SarifLog is a SARIF 2.1.0 document.
	SarifLog struct {
		Schema  string     `json:"$schema"`
		Version string     `json:"version"`
		Runs    []sarifRun `json:"runs"`
	}
	sarifRun struct {
		Tool    sarifTool     `json:"tool"`
		Results []sarifResult `json:"results"`
	}
	sarifTool struct {
		Driver sarifDriver `json:"driver"`
	}
	sarifDriver struct {
		Name           string      `json:"name"`
		Version        string      `json:"version,omitempty"`
		InformationURI string      `json:"informationUri"`
		Rules          []sarifRule `json:"rules"`
	}
	sarifRule struct {
		ID                   string       `json:"id"`
		ShortDescription     sarifMessage `json:"shortDescription"`
		DefaultConfiguration sarifLevel   `json:"defaultConfiguration"`
	}
	sarifLevel struct {
		Level string `json:"level"`
	}
	sarifMessage struct {
		Text string `json:"text"`
	}
	sarifResult struct {
		RuleID    string          `json:"ruleId"`
		Level     string          `json:"level"`
		Message   sarifMessage    `json:"message"`
		Locations []sarifLocation `json:"locations"`
	}
	sarifLocation struct {
		PhysicalLocation sarifPhysical `json:"physicalLocation"`
	}
	sarifPhysical struct {
		ArtifactLocation sarifArtifact `json:"artifactLocation"`
		Region           sarifRegion   `json:"region"`
	}
	sarifArtifact struct {
		URI       string `json:"uri"`
		URIBaseID string `json:"uriBaseId"`
	}
	sarifRegion struct {
		StartLine int `json:"startLine"`
	}
)

func sarifLevelOf(s Severity) string {
	if s == SevError {
		return "error"
	}
	return "warning"
}

// SARIF converts a report to SARIF 2.1.0. File paths are made relative to the
// repository root (the nearest .git above the audited directory), which is what
// GitHub code scanning expects.
func SARIF(rep *Report, toolVersion string) SarifLog {
	driver := sarifDriver{
		Name: "ohmygo", Version: toolVersion,
		InformationURI: "https://github.com/boracomet/ohmyGO",
		Rules:          []sarifRule{},
	}
	for _, r := range Rules {
		driver.Rules = append(driver.Rules, sarifRule{
			ID: r.ID, ShortDescription: sarifMessage{r.Summary},
			DefaultConfiguration: sarifLevel{sarifLevelOf(r.Severity)},
		})
	}
	prefix := ""
	if rel, err := filepath.Rel(repoRoot(rep.CWD), rep.CWD); err == nil && rel != "." {
		prefix = filepath.ToSlash(rel) + "/"
	}
	results := []sarifResult{}
	for _, f := range rep.Findings {
		line := f.Line
		if line < 1 {
			line = 1
		}
		results = append(results, sarifResult{
			RuleID: f.Rule, Level: sarifLevelOf(f.Severity), Message: sarifMessage{f.Message},
			Locations: []sarifLocation{{PhysicalLocation: sarifPhysical{
				ArtifactLocation: sarifArtifact{URI: prefix + f.File, URIBaseID: "%SRCROOT%"},
				Region:           sarifRegion{StartLine: line},
			}}},
		})
	}
	return SarifLog{
		Schema:  "https://json.schemastore.org/sarif-2.1.0.json",
		Version: "2.1.0",
		Runs:    []sarifRun{{Tool: sarifTool{Driver: driver}, Results: results}},
	}
}
