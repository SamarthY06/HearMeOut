package auth

import (
	"crypto/rand"
	"math/big"
)

// Pseudonym pool. Each account is assigned ONE realistic first name (e.g. a
// person named "Jai" is shown to everyone as "Rahul"), the same name in both
// seeker and listener modes. Names intentionally repeat across users - they are
// pseudonyms, not unique handles, and reveal nothing about the real person.
// Mixed Indian + neutral names so the directory feels human, not robotic.
var aliasNames = []string{
	"Aarav", "Aditi", "Ananya", "Arjun", "Aisha", "Aryan", "Avni",
	"Dev", "Diya", "Farhan", "Gaurav", "Isha", "Ishaan", "Jai",
	"Kabir", "Kavya", "Kiran", "Manish", "Meera", "Mira", "Mohit",
	"Naina", "Neha", "Nikhil", "Nisha", "Priya", "Rahul", "Riya",
	"Rohan", "Sahil", "Sana", "Sara", "Simran", "Tara", "Tanvi",
	"Varun", "Veer", "Vikram", "Yash", "Zoya",
	"Alex", "Sam", "Noor", "Eli", "Remy", "Jules", "Sky", "Robin",
}

// GenerateAlias returns a random realistic pseudonym (e.g. "Rahul").
func GenerateAlias() string {
	return aliasNames[randIndex(len(aliasNames))]
}

func randIndex(n int) int {
	if n <= 0 {
		return 0
	}
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0
	}
	return int(v.Int64())
}
