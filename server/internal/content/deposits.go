package content

// DepositCountPrefix and the key of a good form the key of the balance number that says how many
// deposits of the good a match has. The start guarantees may add to it, within the maximum of each region.
const DepositCountPrefix = "deposits_"

// checkDeposits reports deposit regions that do not fit the goods, the map or the balance numbers.
func (l *loader) checkDeposits(set *Set) {
	type claim struct {
		good     GoodRef
		province ProvinceRef
	}
	claims := map[claim]string{}
	least, most := map[GoodRef]int64{}, map[GoodRef]int64{}
	for key, r := range set.Deposits.All() {
		at := l.keys[KindDeposits][key]
		if good, _ := set.Goods.Get(string(r.Good)); good.Deposit == "" {
			l.report(at, "good: %q needs no deposit", r.Good)
		}
		for i, ref := range r.Provinces {
			if province, _ := set.Map.Get(string(ref)); province.Type != ProvinceLand {
				l.report(at, "provinces[%d]: %q is a sea zone", i, ref)
			}
			if first, taken := claims[claim{r.Good, ref}]; taken {
				l.report(at, "provinces[%d]: %q is already in the region %q of the same good", i, ref, first)
			}
			claims[claim{r.Good, ref}] = key
		}
		least[r.Good] += r.Min
		most[r.Good] += r.Max
	}
	for key := range set.Goods.All() {
		good := GoodRef(key)
		highest, placed := most[good]
		if !placed {
			continue
		}
		count, ok := set.Balance.Get(DepositCountPrefix + key)
		at := l.keys[KindBalance][DepositCountPrefix+key]
		if !ok {
			l.report(l.keys[KindGoods][key], "%q has deposit regions, so the balance needs %q", key, DepositCountPrefix+key)
		} else if count.Value < least[good] || count.Value > highest {
			l.report(at, "value: the regions of %q allow from %d to %d deposits, not %d", key, least[good], highest, count.Value)
		}
	}
}
