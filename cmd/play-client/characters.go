package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
)

// choice is what the client knows about the characters. The mutex of the
// picture protects it.
type choice struct {
	list    *playv1alpha1.Characters
	refused *playv1alpha1.Refused
	request uint32 // the newest that was sent
	// leaves is how long the character has to stay after a fight, until ask
	// waits so long.
	leaves time.Duration
	// news receives when anything was heard.
	news chan struct{}
	// serverHasItems: the server has items, and the client asked for them.
	serverHasItems bool
}

var genders = map[playv1alpha1.Look_Gender]string{playv1alpha1.Look_GENDER_MALE: " male", playv1alpha1.Look_GENDER_FEMALE: " female"}

func describe(look *playv1alpha1.Look) string { return look.GetRace() + genders[look.GetGender()] }

// showList says which characters there are. The caller has the mutex.
func (client *client) showList() {
	if len(client.list.GetCharacters()) == 0 {
		fmt.Fprintln(client.output, "You have no characters yet.")
	}
	for _, one := range client.list.GetCharacters() {
		name, note := one.GetName(), ""
		if name == "" {
			name = "(without a name)"
		}
		if one.GetInWorld() {
			note = ", still in the world"
		}
		fmt.Fprintf(client.output, "%d: %s, %s, in %q%s\n", one.GetNumber(), name, describe(one.GetLook())+describeChoices(one.GetLook().GetChoices()), one.GetPlace(), note)
	}
	var looks []string
	for _, look := range client.list.GetLooks() {
		looks = append(looks, fmt.Sprintf("%d %s", look.GetNumber(), describe(look)))
	}
	fmt.Fprintf(client.output, "Looks for a new one: %s.\n", strings.Join(looks, ", "))
	for _, look := range client.list.GetLooks() {
		for _, offers := range client.list.GetOffers() {
			if offers.GetPeople() == look.GetPeople() {
				fmt.Fprintf(client.output, "  %d can choose %s\n", look.GetNumber(), describeOffers(offers))
			}
		}
	}
}

// ask sends a request and waits for its answer.
func (client *client) ask(isAnswered func() bool, message func(request uint32) *playv1alpha1.ClientMessage) error {
	if client.line == nil {
		return errors.New("the line is cut")
	}
	client.mu.Lock()
	client.request++
	request := client.request
	client.refused, client.leaves = nil, 0
	client.mu.Unlock()
	late := time.NewTimer(patience)
	defer late.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	if err := write(ctx, client.line, message(request)); err != nil {
		return err
	}
	for {
		client.mu.Lock()
		refused, isDone := client.refused, isAnswered()
		if client.leaves > 0 {
			late.Reset(patience + client.leaves)
			client.leaves = 0
		}
		client.mu.Unlock()
		if refused.GetRequest() == request {
			if seconds := refused.GetRetrySeconds(); seconds > 0 {
				return fmt.Errorf("refused: %s, try again in %d s", refused.GetReason(), seconds)
			}
			return fmt.Errorf("refused: %s", refused.GetReason())
		}
		if isDone {
			return nil
		}
		select {
		case <-client.news:
		case <-client.ended:
			return errBroke
		case <-late.C:
			return errors.New("the server does not answer")
		}
	}
}

// hasList says whether the list answers the newest request.
func (client *client) hasList() bool { return client.list.GetRequest() == client.request }

// choose handles the commands about characters. It says whether it was one.
func (client *client) choose(words []string) (bool, error) {
	client.mu.Lock()
	isThere := client.arrived != nil
	client.mu.Unlock()
	switch words[0] {
	case "make", "name", "enter", "leave":
	default:
		return false, nil
	}
	if isThere != (words[0] == "leave") {
		if isThere {
			return true, errors.New("leave the world first")
		}
		return true, errors.New("you are not in the world")
	}
	if words[0] == "leave" {
		return true, client.askForList(func(request uint32) *playv1alpha1.ClientMessage {
			return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Leave{Leave: &playv1alpha1.Leave{Request: request}}}
		})
	}
	var choices []uint32
	if words[0] == "make" {
		var err error
		if words, choices, err = cutChoices(words); err != nil {
			return true, err
		}
	}
	number, name := uint64(0), ""
	if len(words) > 1 {
		number, _ = strconv.ParseUint(words[1], 10, 32)
		name = strings.Join(words[2:], " ")
	}
	if number == 0 || (name == "") != (words[0] == "enter") {
		return true, errors.New("type make LOOK NAME [OPTION=VALUE ...], name NUMBER NAME or enter NUMBER, such as make 1 Mira 3=7")
	}
	switch chosen := uint32(number); words[0] {
	case "make":
		return true, client.askForList(func(request uint32) *playv1alpha1.ClientMessage {
			return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_MakeCharacter{MakeCharacter: &playv1alpha1.MakeCharacter{Request: request, Name: name, Look: chosen, Choices: choices}}}
		})
	case "name":
		return true, client.askForList(func(request uint32) *playv1alpha1.ClientMessage {
			return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_NameCharacter{NameCharacter: &playv1alpha1.NameCharacter{Request: request, Character: chosen, Name: name}}}
		})
	default:
		if err := client.ask(func() bool { return client.arrived != nil && client.sights > 0 }, func(request uint32) *playv1alpha1.ClientMessage {
			return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Enter{Enter: &playv1alpha1.Enter{Request: request, Character: chosen}}}
		}); err != nil {
			return true, err
		}
		return true, client.look()
	}
}

func (client *client) askForList(message func(uint32) *playv1alpha1.ClientMessage) error {
	if err := client.ask(client.hasList, message); err != nil {
		return err
	}
	return client.look()
}

// hearChoice takes in a message about characters. The caller has the mutex.
func (client *client) hearChoice(message *playv1alpha1.ServerMessage) {
	switch kind := message.GetMessage().(type) {
	case *playv1alpha1.ServerMessage_Characters:
		client.list = kind.Characters
		client.arrived, client.place, client.waiting, client.isWhole = nil, nil, nil, false
		client.clear()
	case *playv1alpha1.ServerMessage_Refused:
		client.refused = kind.Refused
	case *playv1alpha1.ServerMessage_Leaving:
		client.leaves = time.Duration(kind.Leaving.GetSeconds()) * time.Second
		fmt.Fprintf(client.output, "The character leaves in %v.\n", client.leaves)
	case *playv1alpha1.ServerMessage_Saving:
		if kind.Saving.GetFailing() {
			fmt.Fprintln(client.output, "The server cannot save what you do now.")
		} else {
			fmt.Fprintln(client.output, "The server can save again.")
		}
	}
}
