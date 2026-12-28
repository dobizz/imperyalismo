package bots

import (
	"fmt"

	"github.com/dobizz/imperyalismo/server/internal/content"
)

// CaretakerLevel is how well the caretaker plays, the bot that looks after the nation of a player who is away.
const CaretakerLevel = "medium"

const (
	caretakerAfter = "caretaker_after_hours"
	// mostAway is the longest time after which a caretaker may come, in hours.
	mostAway = 720
)

// CaretakerAfter returns for how many hours a match must have gone on without a player before the caretaker comes.
func CaretakerAfter(set *content.Set) (hours int64, err error) {
	n, ok := set.Balance.Get(caretakerAfter)
	if !ok || n.Value < 1 || n.Value > mostAway {
		return 0, fmt.Errorf("%w: %s must be from 1 to %d", ErrLevels, caretakerAfter, mostAway)
	}
	return n.Value, nil
}
