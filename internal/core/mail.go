package core

import (
	"slices"
	"strconv"
	"strings"
)

// IsMail tells if a network sends each message to a list of people.
func IsMail(network string) bool { return network == "email" }

// SameDiscussion tells if an answer belongs to the chat of an email. The people
// can join or leave, but an answer to other people is a different chat.
func SameDiscussion(chat, answer []string) bool {
	return len(answer) > 1 && (contains(chat, answer) || contains(answer, chat))
}

func contains(all, some []string) bool {
	return !slices.ContainsFunc(some, func(x string) bool { return !slices.Contains(all, x) })
}

// MailPerson is a person of an email. The owner has no address.
type MailPerson struct {
	Address string
	Copy    bool
}

// Mail is the sender of an email and the people who got it.
type Mail struct {
	From string
	To   []MailPerson
}

// MailPeople returns the people of the last email of a discussion, in the order
// and with the copies of the email that started it, and the sender to name. This
// is the person who started the discussion, and not each person who answers. A
// new person who wrote last needs the attention of the owner, and a person who
// left gets no answer.
func MailPeople(first, last Mail, isNew bool) (sender string, people []MailPerson) {
	now := append([]MailPerson{{Address: last.From}}, last.To...)
	for _, p := range slices.Concat([]MailPerson{{Address: first.From}}, first.To, now) {
		if hasPerson(now, p.Address) && !hasPerson(people, p.Address) {
			people = append(people, p)
		}
	}
	if isNew || !hasPerson(now, first.From) {
		return last.From, people
	}
	return first.From, people
}

func hasPerson(list []MailPerson, address string) bool {
	return PlaceInMail(list, address) < len(list)
}

// PlaceInMail is the place of a person in an email. A person who is not in it
// comes after the other ones.
func PlaceInMail(people []MailPerson, address string) int {
	i := slices.IndexFunc(people, func(p MailPerson) bool { return p.Address == address })
	if i < 0 {
		return len(people)
	}
	return i
}

// SenderFirst is the order of an answer: first the sender of the email.
func SenderFirst(sender string, people []MailPerson) []MailPerson {
	i := PlaceInMail(people, sender)
	if i == len(people) {
		return people
	}
	return slices.Concat(people[i:i+1], people[:i], people[i+1:])
}

// PeopleTitle is the title of an email with many people.
func PeopleTitle(names []string) string {
	if len(names) <= 3 {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:2], ", ") + " +" + strconv.Itoa(len(names)-2)
}

// JoinNames writes a list of names in a sentence.
func JoinNames(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// FirstWords is the subject of a new discussion.
func FirstWords(s string) string {
	const limit = 60
	line := strings.Join(strings.Fields(strings.SplitN(strings.TrimSpace(s), "\n", 2)[0]), " ")
	r := []rune(line)
	if len(r) <= limit {
		return line
	}
	cut := string(r[:limit])
	if i := strings.LastIndex(cut, " "); i > 0 {
		cut = cut[:i]
	}
	return cut + "..."
}

// The providers that give an address to everybody.
var publicMail = []string{
	"gmail", "googlemail", "outlook", "hotmail", "live", "msn", "yahoo", "ymail", "icloud", "me", "mac", "aol", "gmx", "web", "mail",
	"proton", "protonmail", "pm", "zoho", "yandex", "fastmail", "hey", "tutanota", "orange", "wanadoo", "free", "sfr", "laposte", "bbox", "numericable", //nolint:misspell // The end of a real domain.
}

// companyDomain returns the domain of a company, without the part of a team or
// of a country office. It is empty for an address of a public provider.
func companyDomain(address string) string {
	_, domain, _ := strings.Cut(strings.ToLower(address), "@")
	parts := strings.Split(domain, ".")
	if len(parts) < 2 {
		return ""
	}
	n := 2
	if len(parts) > 2 && len(parts[len(parts)-1]) == 2 && slices.Contains([]string{"co", "com", "org", "net", "ac", "gov"}, parts[len(parts)-2]) {
		n = 3 // For example "example.co.uk".
	}
	parts = parts[len(parts)-n:]
	if slices.Contains(publicMail, parts[0]) {
		return ""
	}
	return strings.Join(parts, ".")
}

// Company returns the name of the company of an address, for example
// "Northlight". It is empty for an address of a public provider.
func Company(address string) string {
	name, _, _ := strings.Cut(companyDomain(address), ".")
	if name == "" {
		return ""
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

// IsOutside tells if an address is not of the company of the owner. Without a
// company, nobody is outside.
func IsOutside(own, address string) bool {
	company := companyDomain(own)
	return company != "" && companyDomain(address) != company
}
