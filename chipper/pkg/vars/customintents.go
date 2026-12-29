package vars

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"sync"
)

var (
	customIntentsMu     sync.RWMutex
	customIntents       []CustomIntent
	customIntentsExists bool
)

var ErrNoSuchIntent = errors.New("invalid intent number")

func newIntentID() string {
	id := make([]byte, 6)
	rand.Read(id)
	return hex.EncodeToString(id)
}

func giveIntentsIDsLocked() bool {
	changed := false
	used := map[string]bool{}
	for i := range customIntents {
		if customIntents[i].ID == "" || used[customIntents[i].ID] {
			customIntents[i].ID = newIntentID()
			changed = true
		}
		used[customIntents[i].ID] = true
	}
	return changed
}

func GetCustomIntents() []CustomIntent {
	customIntentsMu.RLock()
	defer customIntentsMu.RUnlock()
	return slices.Clone(customIntents)
}

func CustomIntentsExist() bool {
	customIntentsMu.RLock()
	defer customIntentsMu.RUnlock()
	return customIntentsExists
}

func saveCustomIntentsLocked() error {
	b, err := json.Marshal(customIntents)
	if err != nil {
		return err
	}
	return WriteFileAtomic(CustomIntentsPath, b, 0600)
}

func AddCustomIntent(intent CustomIntent) (CustomIntent, error) {
	customIntentsMu.Lock()
	defer customIntentsMu.Unlock()
	intent.ID = newIntentID()
	customIntents = append(customIntents, intent)
	customIntentsExists = true
	return intent, saveCustomIntentsLocked()
}

func findIntentLocked(id string) int {
	return slices.IndexFunc(customIntents, func(intent CustomIntent) bool {
		return intent.ID == id
	})
}

func ReplaceCustomIntent(id string, intent CustomIntent) error {
	customIntentsMu.Lock()
	defer customIntentsMu.Unlock()
	i := findIntentLocked(id)
	if i == -1 {
		return ErrNoSuchIntent
	}
	intent.ID = id
	customIntents[i] = intent
	return saveCustomIntentsLocked()
}

func DeleteCustomIntent(id string) error {
	customIntentsMu.Lock()
	defer customIntentsMu.Unlock()
	i := findIntentLocked(id)
	if i == -1 {
		return ErrNoSuchIntent
	}
	customIntents = slices.Delete(customIntents, i, i+1)
	return saveCustomIntentsLocked()
}

func EditCustomIntent(number int, fn func(intent *CustomIntent) error) error {
	customIntentsMu.Lock()
	defer customIntentsMu.Unlock()
	if number < 1 || number > len(customIntents) {
		return ErrNoSuchIntent
	}
	edited := customIntents[number-1]
	if err := fn(&edited); err != nil {
		return err
	}
	edited.ID = customIntents[number-1].ID
	customIntents[number-1] = edited
	return saveCustomIntentsLocked()
}

func RemoveCustomIntent(number int) error {
	customIntentsMu.Lock()
	defer customIntentsMu.Unlock()
	if number < 1 || number > len(customIntents) {
		return ErrNoSuchIntent
	}
	customIntents = slices.Delete(customIntents, number-1, number)
	return saveCustomIntentsLocked()
}
