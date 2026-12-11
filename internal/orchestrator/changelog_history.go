package orchestrator

import (
	"regexp"
	"strings"
)

type changelogSection struct {
	heading string
	text    string
}

var markdownFence = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})(.*)$")

// changelogSections returns the original bytes of each level-two section outside fenced code.
func changelogSections(document string) (string, []changelogSection) {
	var title string
	var sections []changelogSection
	var fence string
	var offset, start int
	for line := range strings.SplitAfterSeq(document, "\n") {
		heading := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if marker := markdownFence.FindStringSubmatch(heading); marker != nil {
			switch {
			case fence == "":
				fence = marker[1]
			case strings.HasPrefix(marker[1], fence) && strings.TrimSpace(marker[2]) == "":
				fence = ""
			}
		} else if fence == "" && heading == "# Changelog" {
			title = line
		} else if fence == "" && strings.HasPrefix(heading, "## ") {
			if len(sections) > 0 {
				sections[len(sections)-1].text = document[start:offset]
			}
			sections = append(sections, changelogSection{heading: heading})
			start = offset
		}
		offset += len(line)
	}
	if len(sections) > 0 {
		sections[len(sections)-1].text = document[start:]
	}
	return title, sections
}

func mergeChangelogHistory(generated, committed string) string {
	headings := make(map[string]bool)
	generatedTitle, generatedSections := changelogSections(generated)
	for _, section := range generatedSections {
		headings[section.heading] = true
	}
	parts := []string{generated}
	previousTitle, previousSections := changelogSections(committed)
	for _, section := range previousSections {
		if !headings[section.heading] {
			parts = append(parts, section.text)
		}
	}
	if generatedTitle == "" && previousTitle != "" {
		parts = append([]string{previousTitle}, parts...)
	}
	if len(parts) == 1 {
		return generated
	}
	var result strings.Builder
	for _, part := range parts[:len(parts)-1] {
		end := strings.TrimRight(part, "\r\n")
		for end != "" {
			lastLine := strings.LastIndexByte(end, '\n') + 1
			if strings.Trim(end[lastLine:], " \t") != "" {
				break
			}
			end = strings.TrimRight(end[:lastLine], "\r\n")
		}
		result.WriteString(end)
		if strings.HasSuffix(part, "\r\n") {
			result.WriteString("\r\n\r\n")
		} else {
			result.WriteString("\n\n")
		}
	}
	result.WriteString(parts[len(parts)-1])
	return result.String()
}
