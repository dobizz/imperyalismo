// Package tech holds what every nation knows, and simulates research and the spread of technology.
//
// A nation learns everything through one function, whatever the route: [Tech.Learn] for a treaty and later
// events, and [Tech.Advance] for the part that a spy steals. It refuses a technology before its year. The rules
// are in the section Technology and espionage of docs/design/gameplay.md, and the numbers in
// content/balance/technology.yaml.
package tech
