package diplomacy

import "slices"

// Cause says why a relation or a reputation changed. Players see it with its points. The name is part of
// the keys of its balance numbers, relation_<cause> and reputation_<cause>.
type Cause string

// The causes. Below, the actor is the nation that did it. When two nations did it together, either can be
// the actor.
const (
	// TradeAgreement means that two nations signed a trade agreement.
	TradeAgreement Cause = "trade_agreement"
	// TradeCompleted means that one nation delivered goods that the other bought.
	TradeCompleted Cause = "trade_completed"
	// EmbassyOpened means that one nation opened an embassy with the other.
	EmbassyOpened Cause = "embassy_opened"
	// NonAggressionPact means that two nations signed a non-aggression pact.
	NonAggressionPact Cause = "non_aggression_pact"
	// DefensivePact means that two nations signed a defensive pact.
	DefensivePact Cause = "defensive_pact"
	// Alliance means that two nations became allies.
	Alliance Cause = "alliance"
	// RoyalMarriage means that two ruling houses were joined by marriage.
	RoyalMarriage Cause = "royal_marriage"
	// Gift means that one nation gave the other money or goods.
	Gift Cause = "gift"
	// TreatyKept means that the actor honoured a treaty to its end.
	TreatyKept Cause = "treaty_kept"
	// CallHonoured means that the actor joined the war of a partner who called.
	CallHonoured Cause = "call_honoured"
	// PeaceSigned means that two nations ended their war.
	PeaceSigned Cause = "peace_signed"
	// CauseEmbargo means that the actor closed trade with the other nation.
	CauseEmbargo Cause = "embargo"
	// LoanDefault means that the actor did not repay the other nation.
	LoanDefault Cause = "loan_default"
	// SpyCaught means that a spy of the actor was caught by the other nation.
	SpyCaught Cause = "spy_caught"
	// CallRefused means that the actor refused the call of a partner.
	CallRefused Cause = "call_refused"
	// TreatyBroken means that the actor broke a treaty.
	TreatyBroken Cause = "treaty_broken"
	// WarDeclared means that the actor declared war with a cause.
	WarDeclared Cause = "war_declared"
	// WarWithoutCause means that the actor declared war without a cause.
	WarWithoutCause Cause = "war_without_cause"
	// MinorConquered means that the actor conquered a minor nation.
	MinorConquered Cause = "minor_conquered"
	// Condemned means that a Congress condemned the nation. Only its reputation changes, see [Relations.Condemn].
	Condemned Cause = "condemned"
)

// causes gives every cause its number in saved data, so add new causes at the end.
var causes = []Cause{
	TradeAgreement,
	TradeCompleted,
	EmbassyOpened,
	NonAggressionPact,
	DefensivePact,
	Alliance,
	RoyalMarriage,
	Gift,
	TreatyKept,
	CallHonoured,
	PeaceSigned,
	CauseEmbargo,
	LoanDefault,
	SpyCaught,
	CallRefused,
	TreatyBroken,
	WarDeclared,
	WarWithoutCause,
	MinorConquered,
	Condemned,
}

// AllCauses returns every cause, in a fixed order. The caller may change the slice.
func AllCauses() []Cause { return slices.Clone(causes) }
