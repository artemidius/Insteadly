package publicsite

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	catalogueembedded "github.com/artemidius/insteadly/internal/adapters/catalogue/embedded"
)

type packFactPattern struct {
	description string
	re          *regexp.Regexp
}

// packFactPatterns derives the forbidden pack-fact literals from the embedded seed, not
// from a second copy in this test. It covers offer ids, integer price minor units, decimal
// prices and pack credit counts in common pack/credit contexts.
func packFactPatterns(t *testing.T) []packFactPattern {
	t.Helper()
	source, err := catalogueembedded.New()
	if err != nil {
		t.Fatalf("embedded catalogue: %v", err)
	}
	snapshot, err := source.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("catalogue snapshot: %v", err)
	}
	var patterns []packFactPattern
	for _, pack := range snapshot.Packs {
		credits := strconv.Itoa(pack.Credits)
		minor := strconv.FormatInt(pack.PriceMinor, 10)
		major := fmt.Sprintf("%d.%02d", pack.PriceMinor/100, pack.PriceMinor%100)
		patterns = append(patterns,
			packFactPattern{
				description: fmt.Sprintf("%s offer id", pack.OfferID),
				re:          regexp.MustCompile(`\b` + regexp.QuoteMeta(pack.OfferID) + `\b`),
			},
			packFactPattern{
				description: fmt.Sprintf("%s price minor units", pack.OfferID),
				re:          regexp.MustCompile(`\b` + regexp.QuoteMeta(minor) + `\b`),
			},
			packFactPattern{
				description: fmt.Sprintf("%s price decimal", pack.OfferID),
				re:          regexp.MustCompile(`\b` + regexp.QuoteMeta(major) + `\b`),
			},
			packFactPattern{
				description: fmt.Sprintf("%s credit count", pack.OfferID),
				re:          regexp.MustCompile(`(?i)\bcredits?\b["']?\s*[:=]?\s*["']?` + regexp.QuoteMeta(credits) + `\b`),
			},
			packFactPattern{
				description: fmt.Sprintf("%s call count", pack.OfferID),
				re:          regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(credits) + `\b\s*-?\s*calls?\b`),
			},
		)
	}
	return patterns
}

func isTestOrFixturePath(rel string) bool {
	rel = filepath.ToSlash(rel)
	base := filepath.Base(rel)
	if strings.HasSuffix(base, "_test.go") || strings.Contains(base, ".test.") || base == "setupTests.ts" {
		return true
	}
	for _, segment := range strings.Split(rel, "/") {
		switch segment {
		case "test", "tests", "__tests__", "testdata", "node_modules":
			return true
		}
	}
	return false
}

// isLegalContentPath exempts the ported legal pack, whose Terms must state the current
// pack facts as contract text. The guard still scans public-site code and the SPA.
func isLegalContentPath(rel string) bool {
	rel = filepath.ToSlash(rel)
	return strings.Contains(rel, "/content/") && strings.Contains(rel, "/legal/")
}

// TestPackFactsAreNotDuplicatedOutsideSeedAndTests is the plan §6.1 guard: the pack
// numbers are server-owned seed data and must not be copied into public-site production
// code or the SPA source. The seed itself lives in the separate catalogue adapter.
func TestPackFactsAreNotDuplicatedOutsideSeedAndTests(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test file")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	patterns := packFactPatterns(t)

	roots := []string{
		filepath.Join(repoRoot, "internal", "publicsite"),
		filepath.Join(repoRoot, "web", "src"),
	}
	var offenders []string
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if entry.Name() == "node_modules" || entry.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			rel, err := filepath.Rel(repoRoot, path)
			if err != nil {
				return err
			}
			if isTestOrFixturePath(rel) || isLegalContentPath(rel) {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			content := string(data)
			for _, pattern := range patterns {
				loc := pattern.re.FindStringIndex(content)
				if loc == nil {
					continue
				}
				line := 1 + strings.Count(content[:loc[0]], "\n")
				offenders = append(offenders, fmt.Sprintf("%s:%d: %s", filepath.ToSlash(rel), line, pattern.description))
			}
			return nil
		})
		if err != nil {
			t.Fatalf("scan %s: %v", root, err)
		}
	}
	if len(offenders) > 0 {
		t.Fatalf("pack facts duplicated outside the seed and tests:\n%s", strings.Join(offenders, "\n"))
	}
}

func TestPackFactPatternsDetectRepresentativeDuplicates(t *testing.T) {
	patterns := packFactPatterns(t)
	samples := []string{
		`offer := "calls-5"`,
		`"credits": 10`,
		`5-call pack`,
		`price: 399`,
		`€ 3.99`,
	}
	for _, sample := range samples {
		matched := false
		for _, pattern := range patterns {
			if pattern.re.MatchString(sample) {
				matched = true
				break
			}
		}
		if !matched {
			t.Errorf("guard patterns did not detect sample duplicate %q", sample)
		}
	}
}
