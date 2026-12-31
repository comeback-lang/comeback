import CbModel.Proof.Statements

/-!
# Calls: the checker's rules on a call follow the machine

A call makes one loan for each argument it is lent, by its index; the checker names that loan
`temp i`. Which id each such loan gets is known before the call starts: the next free id,
counted along the arguments that make a loan. `ρ` gives these ids for the whole call, so that
the keys of the checker name the same loans from start to end.
-/

namespace CbModel.Proof

open CbModel CbModel.Mir
open CbModel.Checker (Key APath Way ALoan AState Ctx AM ATarget Rule AMade)

set_option linter.unusedSimpArgs false

/-! ## The ids of the loans made for a call -/

/-- Whether an argument makes a loan for the call. -/
def creates (arg : Arg) : Bool :=
  (arg.pass == .lend && arg.value.kind == .copy) || arg.pass == .inout

/-- The id of the loan each argument from index `i` on makes, where the first one made has
id `n`. -/
def tempIds : List Arg → Nat → Nat → Temps
  | [], _, _ => fun _ => none
  | x :: xs, i, n => fun j =>
    if j = i then (if creates x then some n else none)
    else tempIds xs (i + 1) (if creates x then n + 1 else n) j

theorem tempIds_ge : ∀ (xs : List Arg) (i n j id : Nat), tempIds xs i n j = some id → i ≤ j ∧ n ≤ id
  | [], _, _, _, _, h => by simp [tempIds] at h
  | x :: xs, i, n, j, id, h => by
    simp only [tempIds] at h
    split at h
    · rename_i e
      subst e
      split at h
      · cases h; exact ⟨Nat.le_refl _, Nat.le_refl _⟩
      · cases h
    · rename_i e
      have := tempIds_ge xs _ _ j id h
      refine ⟨by omega, ?_⟩
      split at this <;> omega

theorem tempIds_head (x : Arg) (xs : List Arg) (i n : Nat) :
    tempIds (x :: xs) i n i = if creates x then some n else none := by
  simp [tempIds]

theorem tempIds_tail (x : Arg) (xs : List Arg) (i n j : Nat) (h : j ≠ i) :
    tempIds (x :: xs) i n j = tempIds xs (i + 1) (if creates x then n + 1 else n) j := by
  simp [tempIds, h]

/-! ## Lists in step -/

/-- Two lists of one length whose items are related one by one. -/
inductive Pairs {α β : Type} (P : α → β → Prop) : List α → List β → Prop
  | nil : Pairs P [] []
  | cons {x : α} {y : β} {xs : List α} {ys : List β} : P x y → Pairs P xs ys → Pairs P (x :: xs) (y :: ys)

theorem Pairs.snoc {α β : Type} {P : α → β → Prop} :
    ∀ {xs : List α} {ys : List β} {x : α} {y : β}, Pairs P xs ys → P x y → Pairs P (xs ++ [x]) (ys ++ [y])
  | [], [], _, _, .nil, h => .cons h .nil
  | _ :: _, _ :: _, _, _, .cons h1 h2, h => .cons h1 (Pairs.snoc h2 h)

theorem Pairs.mono {α β : Type} {P Q : α → β → Prop} (hPQ : ∀ x y, P x y → Q x y) :
    ∀ {xs : List α} {ys : List β}, Pairs P xs ys → Pairs Q xs ys
  | [], [], .nil => .nil
  | _ :: _, _ :: _, .cons h1 h2 => .cons (hPQ _ _ h1) (Pairs.mono hPQ h2)

theorem Pairs.left {α β : Type} {P : α → β → Prop} :
    ∀ {xs : List α} {ys : List β}, Pairs P xs ys → ∀ x ∈ xs, ∃ y ∈ ys, P x y
  | [], [], .nil, _, hx => by cases hx
  | _ :: _, _ :: _, .cons h1 h2, x, hx => by
    rcases List.mem_cons.mp hx with rfl | hx
    · exact ⟨_, List.mem_cons_self .., h1⟩
    · obtain ⟨y, hy, hp⟩ := Pairs.left h2 x hx
      exact ⟨y, List.mem_cons_of_mem _ hy, hp⟩

theorem Pairs.right {α β : Type} {P : α → β → Prop} :
    ∀ {xs : List α} {ys : List β}, Pairs P xs ys → ∀ y ∈ ys, ∃ x ∈ xs, P x y
  | [], [], .nil, _, hy => by cases hy
  | _ :: _, _ :: _, .cons h1 h2, y, hy => by
    rcases List.mem_cons.mp hy with rfl | hy
    · exact ⟨_, List.mem_cons_self .., h1⟩
    · obtain ⟨x, hx, hp⟩ := Pairs.right h2 y hy
      exact ⟨x, List.mem_cons_of_mem _ hx, hp⟩

/-- What a lent argument is written through, on both sides, if it is written. -/
def OptRel (kid : Key → Option Nat) (hp : Nat → Option Path) : Option Target → Option ATarget → Prop
  | none, none => True
  | some t, some T => TRel kid hp t T
  | _, _ => False

/-! ## Before the call: no loan made for an argument -/

theorem keyLoan_holder_any (s : State) (ρ ρ' : Temps) (d : Nat) :
    keyLoan s ρ (.holder d) = keyLoan s ρ' (.holder d) := rfl

theorem kidOf_holder_any (s : State) (ρ ρ' : Temps) (d : Nat) :
    kidOf s ρ (.holder d) = kidOf s ρ' (.holder d) := rfl

theorem Rel.dropTemps {s : State} {a : AState} {ρ : Temps} (r : Rel noTemps s a)
    (hρ : ∀ j id, ρ j = some id → s.nextLoan ≤ id) : Rel ρ s (Checker.dropTemps a) := by
  refine ⟨r.empty, ?_, ?_, ?_, r.fresh, r.apart⟩
  · intro A' hA' L hL
    simp only [Checker.dropTemps, List.mem_map, List.mem_filter] at hA'
    obtain ⟨A, ⟨hA, hk⟩, rfl⟩ := hA'
    obtain ⟨d, hd⟩ : ∃ d, A.key = .holder d := by
      cases e : A.key with
      | holder d => exact ⟨d, rfl⟩
      | temp j => rw [e] at hk; cases hk
    simp only [hd] at hL
    rw [keyLoan_holder_any s ρ noTemps d, ← hd] at hL
    obtain ⟨⟨w, hw, hwp, hwt, hwr⟩, h2, h3⟩ := r.loans A hA L hL
    refine ⟨⟨{ w with through := w.through.filter (· matches .holder _),
                      rel := w.rel.filter (·.1 matches .holder _) },
      List.mem_map.mpr ⟨w, hw, rfl⟩, hwp, ?_, ?_⟩, h2, h3⟩
    · intro k hk' id hid
      obtain ⟨hkw, hkh⟩ := List.mem_filter.mp hk'
      cases k with
      | holder d' => exact hwt _ hkw id (by rw [kidOf_holder_any s noTemps ρ]; exact hid)
      | temp j => cases hkh
    · intro d' xs hr
      cases h1 : w.rel with
      | none => simp [h1] at hr
      | some r1 =>
        obtain ⟨k1, x1⟩ := r1
        cases k1 with
        | holder d1 =>
          simp only [h1, Option.filter] at hr
          simp at hr
          obtain ⟨rfl, rfl⟩ := hr
          exact hwr _ _ h1
        | temp j1 => simp [h1, Option.filter] at hr
  · intro A' hA' hab
    simp only [Checker.dropTemps, List.mem_map, List.mem_filter] at hA'
    obtain ⟨A, ⟨hA, hk⟩, rfl⟩ := hA'
    obtain ⟨d, hd⟩ : ∃ d, A.key = .holder d := by
      cases e : A.key with
      | holder d => exact ⟨d, rfl⟩
      | temp j => rw [e] at hk; cases hk
    obtain ⟨L, hL⟩ := r.present A hA hab
    refine ⟨L, ?_⟩
    simp only [hd]
    rw [keyLoan_holder_any s ρ noTemps d, ← hd]
    exact hL
  · intro k L hL
    cases k with
    | holder d =>
      rw [keyLoan_holder_any s ρ noTemps d] at hL
      obtain ⟨A, hA, hk⟩ := r.entry _ L hL
      refine ⟨_, List.mem_map.mpr ⟨A, List.mem_filter.mpr ⟨hA, by simp [hk]⟩, rfl⟩, ?_⟩
      exact hk
    | temp j =>
      simp only [keyLoan] at hL
      split at hL
      · rename_i id hid
        have hge := hρ j id hid
        have hm := List.mem_of_find?_eq_some hL
        have he : L.id = id := by simpa using List.find?_some hL
        have := r.fresh L hm
        omega
      · cases hL

/-! ## A loan made for an argument -/

theorem Rel.addTemp {ρ : Temps} {s : State} {a : AState} {i : Nat} {t : Target} {T : ATarget}
    (r : Rel ρ s a) (ht : TRel (kidOf s ρ) (pathOf s) t T) (hi : ρ i = some s.nextLoan)
    (honly : ∀ j, ρ j = some s.nextLoan → j = i) :
    Rel ρ { s with loans := s.loans ++ [Loan.make s.nextLoan none t.path false t.spared],
                   nextLoan := s.nextLoan + 1 }
      { a with loans := a.loans.filter (·.key != .temp i) ++
          [{ key := .temp i, ways := T.ways, hold := false, stale := false, absent := false }] } ∧
    kidOf { s with loans := s.loans ++ [Loan.make s.nextLoan none t.path false t.spared],
                   nextLoan := s.nextLoan + 1 } ρ = kidOf s ρ ∧
    pathOf { s with loans := s.loans ++ [Loan.make s.nextLoan none t.path false t.spared],
                    nextLoan := s.nextLoan + 1 } = pathOf s := by
  let L := Loan.make s.nextLoan none t.path false t.spared
  let s' : State := { s with loans := s.loans ++ [L], nextLoan := s.nextLoan + 1 }
  have hnoid : s.loans.find? (·.id == s.nextLoan) = none := by
    rw [List.find?_eq_none]
    intro x hx e
    have := r.fresh x hx
    simp at e
    omega
  have hk : ∀ k, keyLoan s' ρ k =
      if k = .temp i then some L else keyLoan s ρ k := by
    intro k
    cases k with
    | holder d =>
      simp only [keyLoan_holder, s', List.find?_append]
      have : [L].find? (·.holder == some d) = none := by simp [L, Loan.make]
      simp [this]
    | temp j =>
      simp only [keyLoan, s']
      by_cases e : j = i
      · subst e
        simp only [hi, List.find?_append, hnoid]
        simp [L, Loan.make]
      · simp only [e, ite_false, Key.temp.injEq]
        split
        · rename_i id hid
          have hne : id ≠ s.nextLoan := fun h => e (honly j (h ▸ hid))
          rw [List.find?_append]
          have : [L].find? (·.id == id) = none := by
            simp [L, Loan.make]
            exact Ne.symm hne
          simp [this]
        · rfl
  have hkid : kidOf s' ρ = kidOf s ρ := by
    funext k
    cases k with
    | holder d =>
      rw [kidOf_holder, kidOf_holder, hk]
      simp
    | temp j => rfl
  have hpath : pathOf s' = pathOf s := by
    funext d
    rw [pathOf_holder s' ρ, pathOf_holder s ρ, hk]
    simp
  refine ⟨⟨r.empty, ?_, ?_, ?_, ?_, by rw [hpath]; exact r.apart⟩, hkid, hpath⟩
  · intro A' hA' L' hL'
    rw [hkid, hpath]
    rcases List.mem_append.mp hA' with hA' | hA'
    · obtain ⟨hA1, hA2⟩ := List.mem_filter.mp hA'
      rw [hk, ifNeg (by simpa using hA2)] at hL'
      exact r.loans A' hA1 L' hL'
    · simp only [List.mem_singleton] at hA'
      subst hA'
      rw [hk, ifPos rfl] at hL'
      cases hL'
      obtain ⟨⟨w, hw, hwp, hwt, hwr⟩, _⟩ := ht
      exact ⟨⟨w, hw, hwp, hwt, hwr⟩, fun e => by simp [L, Loan.make] at e, fun e => by cases e⟩
  · intro A' hA' hab
    rcases List.mem_append.mp hA' with hA' | hA'
    · obtain ⟨hA1, hA2⟩ := List.mem_filter.mp hA'
      obtain ⟨L', hL'⟩ := r.present A' hA1 hab
      exact ⟨L', by rw [hk, ifNeg (by simpa using hA2)]; exact hL'⟩
    · simp only [List.mem_singleton] at hA'
      subst hA'
      exact ⟨L, by rw [hk, ifPos rfl]⟩
  · intro k L' hL'
    rw [hk] at hL'
    split at hL'
    · rename_i e
      exact ⟨_, List.mem_append_right _ (List.mem_singleton_self _), e.symm⟩
    · rename_i e
      obtain ⟨A, hA, hAk⟩ := r.entry k L' hL'
      exact ⟨A, List.mem_append_left _ (List.mem_filter.mpr ⟨hA, by simp [hAk, e]⟩), hAk⟩
  · intro L' hL'
    rcases List.mem_append.mp hL' with hL' | hL'
    · exact Nat.lt_succ_of_lt (r.fresh L' hL')
    · simp only [List.mem_singleton] at hL'
      subst hL'
      exact Nat.lt_succ_self _

/-! ## Loops in step -/

theorem forIn_sim {α σm σa : Type} (Inv : List α → σm → σa → State → AState → Prop)
    {fm : α → σm → M (ForInStep σm)} {fa : α → σa → AM (ForInStep σa)}
    (step : ∀ x rest bm ba s a, Inv (x :: rest) bm ba s a → ∀ r a', (fa x ba).run a = .ok (r, a') →
      ∃ bm' ba' s', r = .yield ba' ∧ (fm x bm).run s = .ok (.yield bm', s') ∧ Inv rest bm' ba' s' a') :
    ∀ (xs : List α) (bm : σm) (ba : σa) (s : State) (a : AState), Inv xs bm ba s a →
      ∀ ra a', (forIn xs ba fa).run a = .ok (ra, a') →
      ∃ rm s', (forIn xs bm fm).run s = .ok (rm, s') ∧ Inv [] rm ra s' a'
  | [], bm, ba, s, a, inv, ra, a', h => by
    rw [List.forIn_nil, AM.run_pure] at h
    simp only [Except.ok.injEq, Prod.mk.injEq] at h
    obtain ⟨rfl, rfl⟩ := h
    exact ⟨bm, s, by rw [List.forIn_nil, M.run_pure], inv⟩
  | x :: xs, bm, ba, s, a, inv, ra, a', h => by
    rw [List.forIn_cons, AM.run_bind] at h
    split at h
    · rename_i r a1 h1
      obtain ⟨bm', ba', s1, rfl, hm1, inv1⟩ := step x xs bm ba s a inv r a1 h1
      obtain ⟨rm, s2, hm2, inv2⟩ := forIn_sim Inv step xs bm' ba' s1 a1 inv1 ra a' h
      exact ⟨rm, s2, by rw [List.forIn_cons, M.run_bind, hm1]; exact hm2, inv2⟩
    · cases h

theorem forIn_sim2 {α β σm σa : Type} (P : α → β → Prop) (Inv : σm → σa → State → AState → Prop)
    {fm : α → σm → M (ForInStep σm)} {fa : β → σa → AM (ForInStep σa)}
    (step : ∀ x y bm ba s a, P x y → Inv bm ba s a → ∀ r a', (fa y ba).run a = .ok (r, a') →
      ∃ bm' ba' s', r = .yield ba' ∧ (fm x bm).run s = .ok (.yield bm', s') ∧ Inv bm' ba' s' a') :
    ∀ {xs : List α} {ys : List β}, Pairs P xs ys → ∀ (bm : σm) (ba : σa) (s : State) (a : AState),
      Inv bm ba s a → ∀ ra a', (forIn ys ba fa).run a = .ok (ra, a') →
      ∃ rm s', (forIn xs bm fm).run s = .ok (rm, s') ∧ Inv rm ra s' a'
  | [], [], .nil, bm, ba, s, a, inv, ra, a', h => by
    rw [List.forIn_nil, AM.run_pure] at h
    simp only [Except.ok.injEq, Prod.mk.injEq] at h
    obtain ⟨rfl, rfl⟩ := h
    exact ⟨bm, s, by rw [List.forIn_nil, M.run_pure], inv⟩
  | x :: xs, y :: ys, .cons hxy hp, bm, ba, s, a, inv, ra, a', h => by
    rw [List.forIn_cons, AM.run_bind] at h
    split at h
    · rename_i r a1 h1
      obtain ⟨bm', ba', s1, rfl, hm1, inv1⟩ := step x y bm ba s a hxy inv r a1 h1
      obtain ⟨rm, s2, hm2, inv2⟩ := forIn_sim2 P Inv step hp bm' ba' s1 a1 inv1 ra a' h
      exact ⟨rm, s2, by rw [List.forIn_cons, M.run_bind, hm1]; exact hm2, inv2⟩
    · cases h

/-! ## The argument loop -/

/-- An argument lent to the call, on both sides: the key of its loan, the id that key names,
and what it is written through. -/
def LentRel (ρ : Temps) (K : Key → Option Nat) (H : Nat → Option Path) (pm : Nat × Option Target)
    (pa : Key × Option ATarget) : Prop :=
  ∃ j, pa.1 = .temp j ∧ ρ j = some pm.1 ∧ OptRel K H pm.2 pa.2

/-- What holds after the arguments before index `i`, with `rest` still to come. -/
structure ArgInv (ρ : Temps) (K : Key → Option Nat) (H : Nat → Option Path) (n₀ : Nat) (rest : List Arg) (i : Nat)
    (lm : List (Nat × Option Target)) (la : List (Key × Option ATarget)) (s : State) (a : AState) :
    Prop where
  rel : Rel ρ s a
  kid : kidOf s ρ = K
  ahead : ∀ j, i ≤ j → ρ j = tempIds rest i s.nextLoan j
  behind : ∀ j id, j < i → ρ j = some id → id < s.nextLoan ∧ ∃ x, (Key.temp j, x) ∈ la
  pairs : Pairs (LentRel ρ K H) lm la
  holders : ∀ p ∈ skel s, p.2.1.isSome = true → p.1 < n₀
  path : pathOf s = H

/-- After an argument that makes no loan. -/
theorem ArgInv.skip {ρ : Temps} {K : Key → Option Nat} {H : Nat → Option Path} {n₀ : Nat} {x : Arg} {rest : List Arg}
    {i : Nat} {lm : List (Nat × Option Target)} {la : List (Key × Option ATarget)} {s s' : State}
    {a a' : AState} (inv : ArgInv ρ K H n₀ (x :: rest) i lm la s a) (hc : creates x = false)
    (k : Kept ρ s s' a') : ArgInv ρ K H n₀ rest (i + 1) lm la s' a' := by
  refine ⟨k.rel, by rw [kidOf_eq k.skel]; exact inv.kid, ?_, ?_, inv.pairs, ?_,
    by rw [pathOf_eq k.skel]; exact inv.path⟩
  · intro j hj
    rw [inv.ahead j (by omega), tempIds_tail x rest i _ j (by omega), hc, k.next]
    rfl
  · intro j id hj hid
    by_cases e : j = i
    · subst e
      rw [inv.ahead j (Nat.le_refl _), tempIds_head, hc] at hid
      cases hid
    · obtain ⟨h1, h2⟩ := inv.behind j id (by omega) hid
      exact ⟨k.next ▸ h1, h2⟩
  · rw [k.skel]; exact inv.holders

/-- The loan an argument makes is the only one with its id. -/
theorem ArgInv.only {ρ : Temps} {K : Key → Option Nat} {H : Nat → Option Path} {n₀ : Nat} {x : Arg} {rest : List Arg}
    {i : Nat} {lm : List (Nat × Option Target)} {la : List (Key × Option ATarget)} {s : State}
    {a : AState} (inv : ArgInv ρ K H n₀ (x :: rest) i lm la s a) (hc : creates x = true) :
    ∀ j, ρ j = some s.nextLoan → j = i := by
  intro j hj
  by_cases hlt : j < i
  · have := (inv.behind j _ hlt hj).1
    omega
  · by_cases hne : j = i
    · exact hne
    · rw [inv.ahead j (by omega), tempIds_tail x rest i _ j hne, hc, ifPos rfl] at hj
      have := (tempIds_ge _ _ _ _ _ hj).2
      omega

theorem ArgInv.here {ρ : Temps} {K : Key → Option Nat} {H : Nat → Option Path} {n₀ : Nat} {x : Arg} {rest : List Arg}
    {i : Nat} {lm : List (Nat × Option Target)} {la : List (Key × Option ATarget)} {s : State}
    {a : AState} (inv : ArgInv ρ K H n₀ (x :: rest) i lm la s a) (hc : creates x = true) :
    ρ i = some s.nextLoan := by
  rw [inv.ahead i (Nat.le_refl _), tempIds_head, hc]
  rfl

/-- After an argument that makes a loan. -/
theorem ArgInv.make {ρ : Temps} {K : Key → Option Nat} {H : Nat → Option Path} {n₀ : Nat} {x : Arg} {rest : List Arg}
    {i : Nat} {lm : List (Nat × Option Target)} {la : List (Key × Option ATarget)} {s : State}
    {a₀ a : AState} (inv : ArgInv ρ K H n₀ (x :: rest) i lm la s a₀) (r : Rel ρ s a)
    (hc : creates x = true) {t : Target} {T : ATarget} (ht : TRel (kidOf s ρ) (pathOf s) t T)
    {ot : Option Target} {oT : Option ATarget} (ho : OptRel K H ot oT) :
    ArgInv ρ K H n₀ rest (i + 1) (lm ++ [(s.nextLoan, ot)]) (la ++ [(.temp i, oT)])
      { s with loans := s.loans ++ [Loan.make s.nextLoan none t.path false t.spared],
               nextLoan := s.nextLoan + 1 }
      { a with loans := a.loans.filter (·.key != .temp i) ++
          [{ key := .temp i, ways := T.ways, hold := false, stale := false, absent := false }] } := by
  have hi := inv.here hc
  obtain ⟨r', hk', hp'⟩ := Rel.addTemp r ht hi (inv.only hc)
  refine ⟨r', hk'.trans inv.kid, ?_, ?_, inv.pairs.snoc ⟨i, rfl, hi, ho⟩, ?_, hp'.trans inv.path⟩
  · intro j hj
    rw [inv.ahead j (by omega), tempIds_tail x rest i _ j (by omega), hc]
    rfl
  · intro j id hj hid
    by_cases e : j = i
    · subst e
      rw [hi] at hid
      cases hid
      exact ⟨Nat.lt_succ_self _, _, List.mem_append_right _ (List.mem_singleton_self _)⟩
    · obtain ⟨h1, y, hy⟩ := inv.behind j id (by omega) hid
      exact ⟨Nat.lt_succ_of_lt h1, y, List.mem_append_left _ hy⟩
  · intro p hp hs
    simp only [skel, List.map_append, List.mem_append] at hp
    rcases hp with hp | hp
    · exact inv.holders p hp hs
    · simp only [List.map_cons, List.map_nil, List.mem_singleton, Loan.make] at hp
      subst hp
      simp at hs

theorem TRel.through {kid : Key → Option Nat} {hp : Nat → Option Path} {t : Target} {T : ATarget} {i n : Nat}
    (ht : TRel kid hp t T) (hi : kid (.temp i) = some n) :
    TRel kid hp { path := t.path, via := some (Loan.make n none t.path false t.spared) }
      { ways := T.ways.map fun w => { w with through := .temp i :: w.through },
        via := some (.temp i) } := by
  obtain ⟨⟨w, hw, hwp, hwt, hwr⟩, _⟩ := ht
  refine ⟨⟨_, List.mem_map.mpr ⟨w, hw, rfl⟩, hwp, ?_, hwr⟩, rfl⟩
  intro k hk id hid
  simp only [Target.asLoan, Target.spared, Loan.make, List.mem_cons]
  rcases List.mem_cons.mp hk with rfl | hk
  · rw [hi] at hid
    cases hid
    left; rfl
  · right; exact hwt k hk id hid

/-! ## After the arguments -/

theorem find?_filter_of_mem_imp {α : Type} {l : List α} {p q : α → Bool}
    (h : ∀ x ∈ l, p x = true → q x = true) : (l.filter q).find? p = l.find? p := by
  induction l with
  | nil => rfl
  | cons y ys ih =>
    have ih' := ih fun x hx => h x (List.mem_cons_of_mem _ hx)
    by_cases hp : p y = true
    · have hq := h y (List.mem_cons_self ..) hp
      simp [List.filter_cons, hq, List.find?_cons, hp]
    · by_cases hq : q y = true
      · simp [List.filter_cons, hq, List.find?_cons, hp, ih']
      · simp [List.filter_cons, hq, List.find?_cons, hp, ih']

theorem Rel.endCall {ρ : Temps} {K : Key → Option Nat} {H : Nat → Option Path} {n₀ : Nat} {s : State} {a : AState}
    {lm : List (Nat × Option Target)} {la : List (Key × Option ATarget)}
    (r : Rel ρ s a) (hp : Pairs (LentRel ρ K H) lm la)
    (hall : ∀ j id, ρ j = some id → ∃ x, (Key.temp j, x) ∈ la)
    (hρ0 : ∀ j id, ρ j = some id → n₀ ≤ id)
    (holders : ∀ p ∈ skel s, p.2.1.isSome = true → p.1 < n₀) :
    Rel noTemps { s with loans := s.loans.filter fun L => !lm.any (·.1 == L.id) }
      { a with loans := a.loans.filter fun A => !la.any (·.1 == A.key) } := by
  have lmIds : ∀ p ∈ lm, n₀ ≤ p.1 := by
    intro p hp'
    obtain ⟨q, _, j, _, hj, _⟩ := Pairs.left hp p hp'
    exact hρ0 j p.1 hj
  have laKeys : ∀ q ∈ la, ∃ j, q.1 = .temp j := by
    intro q hq
    obtain ⟨p, _, j, hj, _⟩ := Pairs.right hp q hq
    exact ⟨j, hj⟩
  have hkh : ∀ d, keyLoan { s with loans := s.loans.filter fun L => !lm.any (·.1 == L.id) } noTemps (.holder d) =
      keyLoan s ρ (.holder d) := by
    intro d
    rw [keyLoan_holder, keyLoan_holder]
    apply find?_filter_of_mem_imp
    intro L hLm hL
    have hLh : L.holder = some d := by simpa using hL
    simp only [Bool.not_eq_true', List.any_eq_false, beq_iff_eq]
    intro p hp' e
    have := lmIds p hp'
    have hm : (L.id, L.holder, L.path) ∈ skel s := List.mem_map.mpr ⟨L, hLm, rfl⟩
    have := holders _ hm (by simp [hLh])
    simp only at this
    omega
  have hkid : KidLe (kidOf { s with loans := s.loans.filter fun L => !lm.any (·.1 == L.id) } noTemps)
      (kidOf s ρ) := by
    intro k id hk
    cases k with
    | holder d =>
      rw [kidOf_holder, hkh] at hk
      rw [kidOf_holder]
      exact hk
    | temp j => cases hk
  have hpath : pathOf { s with loans := s.loans.filter fun L => !lm.any (·.1 == L.id) } = pathOf s := by
    funext d
    rw [pathOf_holder _ noTemps, pathOf_holder s ρ, hkh]
  refine ⟨r.empty, ?_, ?_, ?_, ?_, by rw [hpath]; exact r.apart⟩
  · intro A hA L hL
    obtain ⟨hA1, _⟩ := List.mem_filter.mp hA
    cases hk : A.key with
    | holder d =>
      rw [hk, hkh] at hL
      rw [hpath]
      exact ALoan.has_mono (r.loans A hA1 L (hk ▸ hL)) hkid
    | temp j =>
      rw [hk] at hL
      simp [keyLoan, noTemps] at hL
  · intro A hA hab
    obtain ⟨hA1, hA2⟩ := List.mem_filter.mp hA
    obtain ⟨L, hL⟩ := r.present A hA1 hab
    cases hk : A.key with
    | holder d =>
      refine ⟨L, ?_⟩
      rw [hkh, ← hk]
      exact hL
    | temp j =>
      exfalso
      rw [hk] at hL
      simp only [keyLoan] at hL
      split at hL
      · rename_i id hid
        obtain ⟨x, hx⟩ := hall j id hid
        have : la.any (·.1 == A.key) = true := List.any_eq_true.mpr ⟨_, hx, by simp [hk]⟩
        rw [this] at hA2
        cases hA2
      · cases hL
  · intro k L hL
    cases k with
    | holder d =>
      rw [hkh] at hL
      obtain ⟨A, hA, hAk⟩ := r.entry _ L hL
      refine ⟨A, List.mem_filter.mpr ⟨hA, ?_⟩, hAk⟩
      simp only [Bool.not_eq_true', List.any_eq_false, beq_iff_eq]
      intro q hq e
      obtain ⟨j, hj⟩ := laKeys q hq
      rw [hj, hAk] at e
      cases e
    | temp j => simp [keyLoan, noTemps] at hL
  · intro L hL
    exact r.fresh L (List.mem_filter.mp hL).1

/-! ## A call's arguments -/

theorem exists_bind_ok {α : Type} {x : M α} {k : α → M Unit} {s : State} {P : State → Prop}
    (h : ∃ v s1, x.run s = .ok (v, s1) ∧ ∃ s', (k v).run s1 = .ok ((), s') ∧ P s') :
    ∃ s', (x >>= k).run s = .ok ((), s') ∧ P s' := by
  obtain ⟨v, s1, h1, s', h2, hP⟩ := h
  exact ⟨s', by rw [M.run_bind, h1]; exact h2, hP⟩

theorem forIn_sim_goal {α σm σa : Type} (Inv : List α → σm → σa → State → AState → Prop)
    {fm : α → σm → M (ForInStep σm)} {fa : α → σa → AM (ForInStep σa)}
    (step : ∀ x rest bm ba s a, Inv (x :: rest) bm ba s a → ∀ r a', (fa x ba).run a = .ok (r, a') →
      ∃ bm' ba' s', r = .yield ba' ∧ (fm x bm).run s = .ok (.yield bm', s') ∧ Inv rest bm' ba' s' a')
    {xs : List α} {bm : σm} {ba : σa} {s : State} {a : AState} (inv : Inv xs bm ba s a)
    {ra : σa} {a' : AState} (h : (forIn xs ba fa).run a = .ok (ra, a'))
    {Q : σm → State → Prop} (hQ : ∀ rm s', Inv [] rm ra s' a' → Q rm s') :
    ∃ rm s', (forIn xs bm fm).run s = .ok (rm, s') ∧ Q rm s' := by
  obtain ⟨rm, s', hm, hi⟩ := forIn_sim Inv step xs bm ba s a inv ra a' h
  exact ⟨rm, s', hm, hQ rm s' hi⟩

theorem forIn_sim2_goal {α β σm σa : Type} (P : α → β → Prop) (Inv : σm → σa → State → AState → Prop)
    {fm : α → σm → M (ForInStep σm)} {fa : β → σa → AM (ForInStep σa)}
    (step : ∀ x y bm ba s a, P x y → Inv bm ba s a → ∀ r a', (fa y ba).run a = .ok (r, a') →
      ∃ bm' ba' s', r = .yield ba' ∧ (fm x bm).run s = .ok (.yield bm', s') ∧ Inv bm' ba' s' a')
    {xs : List α} {ys : List β} (hp : Pairs P xs ys) {bm : σm} {ba : σa} {s : State} {a : AState}
    (inv : Inv bm ba s a) {ra : σa} {a' : AState} (h : (forIn ys ba fa).run a = .ok (ra, a'))
    {Q : σm → State → Prop} (hQ : ∀ rm s', Inv rm ra s' a' → Q rm s') :
    ∃ rm s', (forIn xs bm fm).run s = .ok (rm, s') ∧ Q rm s' := by
  obtain ⟨rm, s', hm, hi⟩ := forIn_sim2 P Inv step hp bm ba s a inv ra a' h
  exact ⟨rm, s', hm, hQ rm s' hi⟩

theorem callArgs_sim {c : Ctx} {callee : Int} {args : Array Arg} {s : State} {a a' : AState}
    {u : Unit} (r : Rel noTemps s a) (h : (Checker.callArgs c callee args).run a = .ok (u, a')) :
    ∃ s', (callArgs c.prog c.f callee args).run s = .ok ((), s') ∧ Rel noTemps s' a' := by
  let n₀ := s.nextLoan
  let ρ := tempIds args.toList 0 n₀
  let K := kidOf s ρ
  let H := pathOf s
  have hρ0 : ∀ j id, ρ j = some id → n₀ ≤ id := fun j id h => (tempIds_ge _ _ _ _ _ h).2
  have r0 : Rel ρ s (Checker.dropTemps a) := Rel.dropTemps r hρ0
  unfold Checker.callArgs at h
  unfold callArgs
  simp only [AM.run_bind, AM.run_modify] at h
  rw [← Array.forIn_toList] at h
  split at h
  · rename_i ra a1 h1
    simp only []
    refine exists_bind_ok ?_
    rw [← Array.forIn_toList]
    refine forIn_sim_goal
      (fun rest (bm : List (Nat × Option Target) × List Target × Nat)
          (ba : List (Key × Option ATarget) × List ATarget × Nat) s a =>
        bm.2.2 = ba.2.2 ∧ Pairs (TRel K H) bm.2.1 ba.2.1 ∧ ArgInv ρ K H n₀ rest bm.2.2 bm.1 ba.1 s a)
      ?step ?init h1 ?rest
    case init =>
      refine ⟨rfl, .nil, r0, rfl, fun j _ => rfl, fun j _ hj => absurd hj (Nat.not_lt_zero j), .nil, ?_, rfl⟩
      intro p hp _
      obtain ⟨L, hL, rfl⟩ := List.mem_map.mp hp
      exact r.fresh L hL
    case step =>
      intro x rest bm ba s a inv r a' h
      obtain ⟨lm, cm, i⟩ := bm
      obtain ⟨la, ca, i'⟩ := ba
      obtain ⟨hii, hcalled, inv⟩ := inv
      simp only at hii hcalled inv
      subst hii
      cases hp : x.pass <;> simp only [hp] at h ⊢
      case copy | move =>
        have hc : creates x = false := by unfold creates; rw [hp]; rfl
        rw [AM.run_bind] at h
        split at h
        · rename_i v a1 h1
          obtain ⟨s1, hm1, k1⟩ := give_sim inv.rel h1
          simp only [AM.run_pure, Except.ok.injEq, Prod.mk.injEq] at h
          obtain ⟨rfl, rfl⟩ := h
          exact ⟨(lm, cm, i + 1), (la, ca, i + 1), s1, rfl, by rw [M.run_bind, hm1]; rfl, rfl, hcalled,
            inv.skip hc k1⟩
        · cases h
      case lend =>
        by_cases hk : (x.value.kind == OperandKind.copy) = true
        · have hc : creates x = true := by unfold creates; rw [hp, hk]; rfl
          simp only [hk, ite_true, AM.run_bind] at h
          simp only [hk, ite_true]
          split at h
          · rename_i T a1 h1
            obtain ⟨rfl, t, hm1, ht⟩ := resolve_sim inv.rel h1
            by_cases hl : lentToBeCalled c.prog c.f callee i x.value = true
            · -- The function value is lent to be called: the call writes the place that holds it.
              simp only [hl, ite_true, AM.run_ite] at h
              by_cases hall : (T.paths.all fun ap => mayCall c.prog c.f ap.path) = true
              · simp only [hall, Bool.not_true, Bool.false_eq_true, ite_false, AM.run_bind] at h
                split at h
                · rename_i v a2 h2
                  obtain ⟨rfl, hm2⟩ := mustHold_sim inv.rel ht h2
                  simp only [AM.run_modify, AM.run_pure, Except.ok.injEq, Prod.mk.injEq] at h
                  obtain ⟨rfl, rfl⟩ := h
                  have hmc : mayCall c.prog c.f t.path = true := by
                    obtain ⟨⟨tw, htw, htwp, _⟩, _⟩ := ht
                    simp only [Target.asLoan] at htwp
                    exact mayCall_of_has htwp
                      (List.all_eq_true.mp hall _ (List.mem_map.mpr ⟨tw, htw, rfl⟩))
                  have hth := TRel.through (i := i) ht (inv.here hc)
                  refine ⟨(lm ++ [(s.nextLoan, none)],
                      cm ++ [{ path := t.path,
                               via := some (Loan.make s.nextLoan none t.path false t.spared) }], i + 1),
                    (la ++ [(.temp i, none)],
                      ca ++ [{ ways := (T.ways.map fun w => { w with through := .temp i :: w.through }),
                               via := some (.temp i) }], i + 1),
                    { s with loans := s.loans ++ [Loan.make s.nextLoan none t.path false t.spared],
                             nextLoan := s.nextLoan + 1 },
                    rfl, ?_, rfl, hcalled.snoc (by rw [← inv.kid, ← inv.path]; exact hth),
                    inv.make inv.rel hc ht (ot := none) (oT := none) trivial⟩
                  simp only [M.run_bind, hm1, hm2, M.run_get, M.run_modify, M.run_pure, M.run_ite, hl, hmc,
                    ite_true, Bool.not_true, Bool.false_eq_true, ite_false]
                · cases h
              · simp only [hall, Bool.not_false, ite_true, AM.run_bind, AM.run_throw] at h
                cases h
            · simp only [hl, Bool.false_eq_true, ite_false, AM.run_bind] at h
              split at h
              · rename_i v a2 h2
                obtain ⟨hm2, r2⟩ := read_sim inv.rel ht h2
                simp only [AM.run_modify, AM.run_pure, Except.ok.injEq, Prod.mk.injEq] at h
                obtain ⟨rfl, rfl⟩ := h
                refine ⟨(lm ++ [(s.nextLoan, none)], cm, i + 1), (la ++ [(.temp i, none)], ca, i + 1),
                  { s with loans := s.loans ++ [Loan.make s.nextLoan none t.path false t.spared],
                           nextLoan := s.nextLoan + 1 },
                  rfl, ?_, rfl, hcalled, inv.make r2 hc ht (ot := none) (oT := none) trivial⟩
                simp only [M.run_bind, hm1, hm2, M.run_get, M.run_modify, M.run_pure, M.run_ite, hl,
                  Bool.false_eq_true, ite_false]
              · cases h
          · cases h
        · have hc : creates x = false := by
            unfold creates; rw [hp]; simp only [Bool.not_eq_true] at hk; rw [hk]; rfl
          simp only [hk, Bool.false_eq_true, ite_false, AM.run_bind] at h
          simp only [hk, Bool.false_eq_true, ite_false]
          split at h
          · rename_i v a1 h1
            obtain ⟨s1, hm1, k1⟩ := use_sim inv.rel h1
            simp only [AM.run_pure, Except.ok.injEq, Prod.mk.injEq] at h
            obtain ⟨rfl, rfl⟩ := h
            exact ⟨(lm, cm, i + 1), (la, ca, i + 1), s1, rfl, by rw [M.run_bind, hm1]; rfl, rfl, hcalled,
              inv.skip hc k1⟩
          · cases h
      case inout =>
        have hc : creates x = true := by unfold creates; rw [hp]; rfl
        rw [AM.run_bind] at h
        split at h
        · rename_i T a1 h1
          obtain ⟨rfl, t, hm1, ht⟩ := resolve_sim inv.rel h1
          rw [AM.run_bind] at h
          split at h
          · rename_i v a2 h2
            obtain ⟨rfl, hm2⟩ := mustHold_sim inv.rel ht h2
            simp only [AM.run_bind, AM.run_modify, AM.run_ite] at h
            have hth := TRel.through (i := i) ht (inv.here hc)
            by_cases hl : (!writesWhole c.prog callee i &&
                isMutating c.prog.types (placeType c.prog c.f x.value.place)) = true
            · -- A literal captured the function value and only calls it: a write of its place.
              simp only [hl, ite_true] at h
              by_cases hall : (T.paths.all fun ap => mayCall c.prog c.f ap.path) = true
              · simp only [hall, Bool.not_true, Bool.false_eq_true, ite_false, AM.run_pure, Except.ok.injEq,
                  Prod.mk.injEq] at h
                obtain ⟨rfl, rfl⟩ := h
                have hmc : mayCall c.prog c.f t.path = true := by
                  obtain ⟨⟨tw, htw, htwp, _⟩, _⟩ := ht
                  simp only [Target.asLoan] at htwp
                  exact mayCall_of_has htwp
                    (List.all_eq_true.mp hall _ (List.mem_map.mpr ⟨tw, htw, rfl⟩))
                refine ⟨(lm ++ [(s.nextLoan, none)],
                    cm ++ [{ path := t.path,
                             via := some (Loan.make s.nextLoan none t.path false t.spared) }], i + 1),
                  (la ++ [(.temp i, none)],
                    ca ++ [{ ways := (T.ways.map fun w => { w with through := .temp i :: w.through }),
                             via := some (.temp i) }], i + 1),
                  { s with loans := s.loans ++ [Loan.make s.nextLoan none t.path false t.spared],
                           nextLoan := s.nextLoan + 1 },
                  rfl, ?_, rfl, hcalled.snoc (by rw [← inv.kid, ← inv.path]; exact hth),
                  inv.make inv.rel hc ht (ot := none) (oT := none) trivial⟩
                simp only [M.run_bind, hm1, hm2, M.run_get, M.run_modify, M.run_pure, M.run_ite, hl, hmc,
                  ite_true, Bool.not_true, Bool.false_eq_true, ite_false]
              · simp only [hall, Bool.not_false, ite_true, AM.run_bind, AM.run_throw] at h
                cases h
            · simp only [hl, Bool.false_eq_true, ite_false, AM.run_pure, Except.ok.injEq, Prod.mk.injEq] at h
              obtain ⟨rfl, rfl⟩ := h
              let L := Loan.make s.nextLoan none t.path false t.spared
              let th : Target := { path := t.path, via := some L }
              let TH : ATarget :=
                { ways := (T.ways.map fun w => { w with through := .temp i :: w.through }),
                  via := some (.temp i) }
              have ho : OptRel K H (some (if writesWhole c.prog callee i = true then th else th.elem))
                  (some (if writesWhole c.prog callee i = true then TH else TH.elem c.limit)) := by
                simp only [OptRel]
                rw [← inv.kid, ← inv.path]
                split
                · exact hth
                · exact hth.elem c.limit
              refine ⟨(lm ++ [(s.nextLoan, some (if writesWhole c.prog callee i = true then th else th.elem))],
                  cm, i + 1),
                (la ++ [(.temp i, some (if writesWhole c.prog callee i = true then TH else TH.elem c.limit))],
                  ca, i + 1),
                { s with loans := s.loans ++ [L], nextLoan := s.nextLoan + 1 },
                rfl, ?_, rfl, hcalled, inv.make inv.rel hc ht ho⟩
              simp only [M.run_bind, hm1, hm2, M.run_get, M.run_modify, M.run_pure, M.run_ite, hl,
                Bool.false_eq_true, ite_false]
              rfl
          · cases h
        · cases h
      case ref =>
        simp only [AM.run_bind, AM.run_throw] at h
        cases h
    case rest =>
      intro rm s1 inv1
      obtain ⟨hii, hcalled1, inv1⟩ := inv1
      obtain ⟨lm, cm, i⟩ := rm
      obtain ⟨la, ca, i'⟩ := ra
      simp only at hii hcalled1 inv1 h ⊢
      subst hii
      split at h
      · rename_i v2 a2 h2
        refine exists_bind_ok ?_
        refine forIn_sim2_goal (LentRel ρ K H) (fun (_ : PUnit) (_ : PUnit) s' a' => Kept ρ s1 s' a')
          ?step2 inv1.pairs (Kept.refl inv1.rel) h2 ?rest2
        case step2 =>
          intro x y bm ba s' a' hxy k r a'' h
          obtain ⟨j, hj1, hj2, ho⟩ := hxy
          obtain ⟨id, ot⟩ := x
          obtain ⟨kk, oT⟩ := y
          cases ot <;> cases oT <;> simp only [OptRel] at ho
          · simp only [AM.run_pure, Except.ok.injEq, Prod.mk.injEq] at h
            obtain ⟨rfl, rfl⟩ := h
            exact ⟨(), (), s', rfl, rfl, k⟩
          · rename_i t T
            simp only [AM.run_bind] at h
            split at h
            · rename_i v a3 h3
              have hK : kidOf s' ρ = K := by rw [kidOf_eq k.skel]; exact inv1.kid
              have hH : pathOf s' = H := by rw [pathOf_eq k.skel]; exact inv1.path
              obtain ⟨s'', hm, k'⟩ := write_sim k.rel (by rw [hK, hH]; exact ho) h3
              simp only [AM.run_pure, Except.ok.injEq, Prod.mk.injEq] at h
              obtain ⟨rfl, rfl⟩ := h
              exact ⟨(), (), s'', rfl, by simp only [M.run_bind, hm, M.run_pure], k.trans k'⟩
            · cases h
        case rest2 =>
          intro _ s2 k2
          split at h
          · -- Each function value that was lent to be called is called: a write of its place.
            rename_i vc ac hcl
            refine exists_bind_ok ?_
            refine forIn_sim2_goal (TRel K H) (fun (_ : PUnit) (_ : PUnit) s' a' => Kept ρ s1 s' a')
              ?stepc hcalled1 k2 hcl ?restc
            case stepc =>
              intro x y bm ba s' a' hxy k r a'' h
              simp only [AM.run_bind] at h
              split at h
              · rename_i v a3 h3
                have hK : kidOf s' ρ = K := by rw [kidOf_eq k.skel]; exact inv1.kid
                have hH : pathOf s' = H := by rw [pathOf_eq k.skel]; exact inv1.path
                obtain ⟨s'', hm, k', -, -⟩ := makeStale_sim k.rel (by rw [hK, hH]; exact hxy) h3
                simp only [AM.run_pure, Except.ok.injEq, Prod.mk.injEq] at h
                obtain ⟨rfl, rfl⟩ := h
                exact ⟨(), (), s'', rfl, by simp only [M.run_bind, hm, M.run_pure], k.trans k'⟩
              · cases h
            case restc =>
              intro _ sc kc
              split at h
              · rename_i v3 a3 h3
                refine exists_bind_ok ?_
                refine forIn_sim2_goal (LentRel ρ K H) (fun (_ : PUnit) (_ : PUnit) s' a' => s' = sc ∧ a' = ac)
                  ?step3 inv1.pairs ⟨rfl, rfl⟩ h3 ?rest3
                case step3 =>
                  intro x y bm ba s' a' hxy ⟨hs', ha'⟩ r a'' h
                  subst hs' ha'
                  obtain ⟨j, hj1, hj2, _⟩ := hxy
                  simp only [AM.run_bind, AM.run_get, AM.run_ite] at h
                  split at h
                  · simp only [AM.run_bind, AM.run_throw] at h
                    cases h
                  · rename_i hcond
                    simp only [AM.run_pure, Except.ok.injEq, Prod.mk.injEq] at h
                    obtain ⟨rfl, rfl⟩ := h
                    have hm : (s'.loans.find? (·.id == x.fst)).any (·.stale) = false := by
                      cases hf : s'.loans.find? (·.id == x.fst) with
                      | none => rfl
                      | some L =>
                        have hL : keyLoan s' ρ (.temp j) = some L := by
                          simp only [keyLoan, hj2]; exact hf
                        obtain ⟨A, hA, hAk⟩ := kc.rel.entry _ L hL
                        have hs := (List.find?_isSome (p := fun l : ALoan => l.key == y.fst)).mpr ⟨A, hA, by simp [hAk, hj1]⟩
                        obtain ⟨A', hA'⟩ := Option.isSome_iff_exists.mp hs
                        have hA'm := List.mem_of_find?_eq_some hA'
                        have hA'k : A'.key = .temp j := by
                          have := List.find?_some hA'
                          simp only [beq_iff_eq] at this
                          rw [this, hj1]
                        have has := kc.rel.loans A' hA'm L (by rw [hA'k]; exact hL)
                        rw [hA'] at hcond
                        simp only [Option.any_some] at hcond ⊢
                        cases e : L.stale
                        · rfl
                        · exact absurd (has.2.1 e) hcond
                    refine ⟨(), (), s', rfl, ?_, rfl, rfl⟩
                    simp only [M.run_bind, M.run_get, M.run_ite, hm, Bool.false_eq_true, ite_false, M.run_pure]
                case rest3 =>
                  intro _ s3 ⟨hs3, ha3⟩
                  subst hs3 ha3
                  simp only [AM.run_modify, Except.ok.injEq, Prod.mk.injEq] at h
                  obtain ⟨-, rfl⟩ := h
                  refine ⟨_, rfl, ?_⟩
                  refine Rel.endCall kc.rel inv1.pairs ?_ hρ0 (by rw [kc.skel]; exact inv1.holders)
                  intro j id hj
                  by_cases hlt : j < i
                  · exact (inv1.behind j id hlt hj).2
                  · rw [inv1.ahead j (by omega)] at hj
                    simp [tempIds] at hj
              · cases h
          · cases h
      · cases h
  · cases h

end CbModel.Proof
