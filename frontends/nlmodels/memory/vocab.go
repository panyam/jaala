package memory

import (
	"github.com/panyam/jaala/datalog"
	"github.com/panyam/jaala/frontends/nl"
	"github.com/panyam/jaala/ns"
	"github.com/panyam/jaala/stdlib"
)

// The memory's relations.
const (
	// RelSession holds one row per ingested session: its id and its date as the history writes it.
	RelSession = "session"
	// RelFact holds what either speaker said is so: a subject, an attribute of it and its value. The
	// subject and attribute are its key, so a later statement replaces an earlier one.
	RelFact = "fact"
	// RelEvent holds what either speaker said happened, and when.
	RelEvent = "event"
	// RelUnextracted holds the id of each session whose extraction was refused on every try. The
	// memory keeps its text, so read_session still reads it.
	RelUnextracted = "unextracted"
	// RelTurn holds each message of each session as written: the session's id, the message's place
	// in it from 0, who wrote it ("user" or "assistant"), and its text (#611).
	RelTurn = "turn"
)

// declare adds the memory's relations to src.
func declare(src *ns.TimedMemSource) {
	src.DeclareSchema(RelSession, ns.Schema{Arity: 2, Labels: []string{"id", "date"},
		Doc: "A conversation session and the date it took place, as written in the history. The memory writes these itself."})
	src.DeclareSchema(RelFact, ns.Schema{Arity: 3, Labels: []string{"subject", "attribute", "value"},
		Doc: `Something said in the session to be so, by the user or the assistant: "user", "assistant" for what the assistant said or recommended, or another subject; an attribute of it in a few lowercase words; and its value. A later statement about the same subject and attribute replaces the earlier one.`})
	src.DeclareSchema(RelEvent, ns.Schema{Arity: 2, Labels: []string{"what", "date"},
		Doc: `Something said in the session to have happened, in a few words, and the date it happened as YYYY/MM/DD, worked out from the session's date when the text says "yesterday" or "last week".`})
	src.DeclareSchema(RelUnextracted, ns.Schema{Arity: 1, Labels: []string{"session"},
		Doc: "A session the memory holds no facts from, because its extraction was refused. Read its text with read_session. The memory writes these itself."})
	src.DeclareSchema(RelTurn, ns.Schema{Arity: 4, Labels: []string{"session", "index", "role", "text"},
		Doc: `One message of a session as written: the session's id, the message's place in it from 0, "user" or "assistant", and its text. Match words in the text with str.contains or str.match. The memory writes these itself.`})
}

// vocabulary is the memory's relations over src, with jaala's language and its standard library.
func vocabulary(src *ns.TimedMemSource) (*ns.Vocabulary, error) {
	declare(src)
	v, err := ns.NewVocabulary(src)
	if err != nil {
		return nil, err
	}
	if err := v.AddLanguage(datalog.Language); err != nil {
		return nil, err
	}
	if err := stdlib.Register(v); err != nil {
		return nil, err
	}
	return v, nil
}

// Pack is the memory's domain for nl: what the data is about, the keys that make a later fact replace
// an earlier one, an example of a session read into facts and events, and a question matching an
// attribute by its words, since extraction words attributes freely (#611). New sets its Hint.
func Pack() *nl.Pack {
	return &nl.Pack{
		About: "What a user and an assistant said across dated chat sessions: facts about the user and their world, what the assistant told or recommended, and events with the dates they happened.",
		Keys:  map[string][]int{RelFact: {0, 1}},
		Examples: []nl.Example{{
			Question: "What breed is my dog?",
			Program:  `fact("user", ?attribute, ?breed), str.contains(?attribute, "dog"), str.contains(?attribute, "breed") => ?attribute, ?breed`,
		}},
		ExtractExamples: []nl.ExtractExample{{
			Text: "Session s1, 2023/05/20 (Sat) 10:02\nuser: I just moved to Denver, and I adopted a beagle yesterday.\nassistant: Congratulations on the new dog! I'd recommend Wag Street Park for walks.",
			Lines: `+ fact("user", "lives in", "Denver") from "I just moved to Denver"
+ fact("user", "dog breed", "beagle") from "I adopted a beagle"
+ event("adopted a beagle", "2023/05/19") from "I adopted a beagle yesterday"
+ fact("assistant", "recommended dog park", "Wag Street Park") from "I'd recommend Wag Street Park for walks"`,
		}},
	}
}
