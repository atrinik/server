package world

import (
	"errors"
	"fmt"
)

// ageGroup is the field that says whether somebody is a child or a teen. Those are
// people of the world whom nobody can harm: they never have a Fighter, whatever else
// the world says about them, and notice nobody. No player can be one.
const ageGroup = "age_group"

// paceOf says how fast somebody of an age group walks, compared with a grown person.
// Browsers draw their steps for that. A word that nobody knows is a mistake, and must
// not take the protection away.
func paceOf(group any) (pace float64, isYounger bool, err error) {
	switch group {
	case "adult":
		return 1, false, nil
	case "child":
		return 0.66, true, nil
	case "teen":
		return 0.88, true, nil
	}
	return 0, false, fmt.Errorf("the age group %v is none of child, teen and adult", group)
}

// pace is that of whom the fields describe. Without an age group it is a grown person.
func (own fields) pace() (pace float64, isYounger bool, err error) {
	group, isThere := own[ageGroup]
	if !isThere {
		return 1, false, nil
	}
	return paceOf(group)
}

// staysYounger is an error if somebody who is a child or a teen in what the fields
// build on is a grown person in them, or nobody knows what.
func (own fields) staysYounger(before fields) error {
	if _, wasYounger, err := before.pace(); err != nil || !wasYounger {
		return err
	}
	if _, isYounger, err := own.pace(); err != nil || !isYounger {
		return errors.Join(errors.New("a child or a teen cannot be made a grown person"), err)
	}
	return nil
}
