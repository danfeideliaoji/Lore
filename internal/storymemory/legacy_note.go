package storymemory

import "fmt"

// validateLegacyNote protects the serialized contract of old journals.
func validateLegacyNote(note *DirectorNote) error {
	if note == nil {
		return nil
	} // Existing journals keep their original serialized form.
	if !note.Checked || note.Revisions < 0 || note.Revisions > 1 || !validText(note.Intent, 240) || !validText(note.Goal, 240) {
		return fmt.Errorf("invalid director note")
	}
	for i, values := range [][]string{note.PendingOutcomes, note.NPCReactions, note.Lore, note.Threads} {
		max := 4
		if i == 2 {
			max = 5
		}
		if len(values) > max {
			return fmt.Errorf("director capacity exceeded")
		}
		for _, value := range values {
			if !validText(value, 240) {
				return fmt.Errorf("invalid director text")
			}
		}
	}
	return nil
}
