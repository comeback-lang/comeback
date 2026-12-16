import CbModel.Proof.Paths

/-!
# The relation between the machine and the checker

When a summary of the checker stands for a state of the machine. Every key of the checker
names a loan of the machine: a local names the first loan it holds, and an argument of a call
names the loan made for it, by its id, which `ρ` gives. Each entry of the summary stands for
the loan its key names, every place that holds no value is listed, every loan of the
machine that a key names has an entry, and two locals kept apart hold loans that reach places
that do not overlap.
-/

namespace CbModel.Proof

open CbModel CbModel.Mir CbModel.Checker

/-! ## Keys and loans -/

/-- The ids of the loans made for the arguments of a call, by the index of the argument. -/
abbrev Temps := Nat → Option Nat

/-- No loan made for a call: the case outside a call. -/
def noTemps : Temps := fun _ => none

/-- The loan a key names in a state of the machine. -/
def keyLoan (s : State) (ρ : Temps) : Key → Option Loan
  | .holder d => s.loans.find? (·.holder == some d)
  | .temp i =>
    match ρ i with
    | some id => s.loans.find? (·.id == id)
    | none => none

/-- The ids, the holders and the places of the loans of a state, in order: all that says
which loan a local names, and where it is. -/
def skel (s : State) : List (Nat × Option Nat × Path) := s.loans.map fun L => (L.id, L.holder, L.path)

/-- The id of the loan a key names, or is to name: a local by the ids and holders of the
loans, an argument of a call by `ρ`. -/
def kidS (σ : List (Nat × Option Nat × Path)) (ρ : Temps) : Key → Option Nat
  | .holder d => (σ.find? (·.2.1 == some d)).map (·.1)
  | .temp i => ρ i

/-- The id of the loan a key names in a state. -/
abbrev kidOf (s : State) (ρ : Temps) : Key → Option Nat := kidS (skel s) ρ

/-- The place the loan of a local reaches, by the ids, holders and places of the loans. -/
def pathS (σ : List (Nat × Option Nat × Path)) (d : Nat) : Option Path :=
  (σ.find? (·.2.1 == some d)).map (·.2.2)

/-- The place the loan of a local reaches in a state. -/
abbrev pathOf (s : State) : Nat → Option Path := pathS (skel s)

theorem pathOf_holder (s : State) (ρ : Temps) (d : Nat) :
    pathOf s d = (keyLoan s ρ (.holder d)).map (·.path) := by
  simp only [pathOf, pathS, keyLoan, skel, List.find?_map, Option.map_map]
  rfl

theorem kidOf_holder (s : State) (ρ : Temps) (d : Nat) :
    kidOf s ρ (.holder d) = (keyLoan s ρ (.holder d)).map (·.id) := by
  simp only [kidOf, kidS, keyLoan, skel, List.find?_map, Option.map_map]
  rfl

theorem kidOf_of_keyLoan {s : State} {ρ : Temps} {k : Key} {L : Loan}
    (h : keyLoan s ρ k = some L) : kidOf s ρ k = some L.id := by
  cases k with
  | holder d => rw [kidOf_holder, h]; rfl
  | temp i =>
    simp only [kidOf, kidS]
    simp only [keyLoan] at h
    split at h
    · rename_i id hid
      have := List.find?_some h
      simp only [beq_iff_eq] at this
      rw [hid, this]
    · cases h

/-! ## Standing for -/

/-- A way of the checker stands for a loan of the machine: the loan reaches a place the way
may reach, it was made through the loan of every key the way names, and where the way keeps
the steps it took from the loan of a local, that local holds a loan, and the place of that
loan followed by those steps is the place the loan reaches. `hp` gives the place of the loan
each local holds. -/
def _root_.CbModel.Checker.Way.has (kid : Key → Option Nat) (hp : Nat → Option Path) (w : Way)
    (L : Loan) : Prop :=
  w.path.has L.path ∧ (∀ k ∈ w.through, ∀ id, kid k = some id → id ∈ L.through) ∧
    ∀ d xs, w.rel = some (.holder d, xs) →
      ∃ p, hp d = some p ∧ L.path = { root := p.root, steps := p.steps ++ xs }

/-- An entry of the checker stands for a loan of the machine. -/
def _root_.CbModel.Checker.ALoan.has (kid : Key → Option Nat) (hp : Nat → Option Path) (A : ALoan)
    (L : Loan) : Prop :=
  (∃ w ∈ A.ways, w.has kid hp L) ∧ (L.stale = true → A.stale = true) ∧ (A.hold = true → L.hold = true)

/-- A summary of the checker stands for a state of the machine. -/
structure Rel (ρ : Temps) (s : State) (a : AState) : Prop where
  empty : ∀ e ∈ s.empty, e ∈ a.empty
  loans : ∀ A ∈ a.loans, ∀ L, keyLoan s ρ A.key = some L → A.has (kidOf s ρ) (pathOf s) L
  present : ∀ A ∈ a.loans, A.absent = false → ∃ L, keyLoan s ρ A.key = some L
  entry : ∀ k L, keyLoan s ρ k = some L → ∃ A ∈ a.loans, A.key = k
  fresh : ∀ L ∈ s.loans, L.id < s.nextLoan
  apart : ∀ x ∈ a.apart, ∀ p q, pathOf s x.1 = some p → pathOf s x.2 = some q → p.overlaps q = false

theorem Rel.keptApart {ρ : Temps} {s : State} {a : AState} (r : Rel ρ s a) {d e : Nat}
    (h : isApart a.apart d e = true) {p q : Path} (hp : pathOf s d = some p)
    (hq : pathOf s e = some q) : p.overlaps q = false := by
  unfold isApart at h
  simp only [Bool.or_eq_true, List.contains_iff_mem] at h
  rcases h with h | h
  · exact r.apart _ h p q hp hq
  · rw [Path.overlaps_comm]; exact r.apart _ h q p hq hp

/-- What a write through a target is, seen as a loan: it reaches the target's place and
leaves the loans it spares as they are. -/
def _root_.CbModel.Target.asLoan (t : Target) : Loan :=
  { id := 0, holder := none, path := t.path, hold := false, through := t.spared, stale := false }

/-- A target of the checker stands for a target of the machine: some way of it reaches the
place, and a write through it leaves the loan of every key the way names as it is. -/
def TRel (kid : Key → Option Nat) (hp : Nat → Option Path) (t : Target) (T : ATarget) : Prop :=
  (∃ w ∈ T.ways, w.has kid hp t.asLoan) ∧ T.via.isSome = t.via.isSome

/-- Fewer keys known: fewer claims. -/
def KidLe (kid' kid : Key → Option Nat) : Prop := ∀ k id, kid' k = some id → kid k = some id

theorem Way.has_mono {kid kid' : Key → Option Nat} {hp : Nat → Option Path} {w : Way} {L : Loan}
    (h : w.has kid hp L) (le : KidLe kid' kid) : w.has kid' hp L :=
  ⟨h.1, fun k hk id e => h.2.1 k hk id (le k id e), h.2.2⟩

theorem ALoan.has_mono {kid kid' : Key → Option Nat} {hp : Nat → Option Path} {A : ALoan} {L : Loan}
    (h : A.has kid hp L) (le : KidLe kid' kid) : A.has kid' hp L := by
  obtain ⟨⟨w, hw, hh⟩, h2, h3⟩ := h
  exact ⟨⟨w, hw, Way.has_mono hh le⟩, h2, h3⟩

theorem TRel.mono {kid kid' : Key → Option Nat} {hp : Nat → Option Path} {t : Target} {T : ATarget}
    (h : TRel kid hp t T) (le : KidLe kid' kid) : TRel kid' hp t T := by
  obtain ⟨⟨w, hw, hh⟩, hv⟩ := h
  exact ⟨⟨w, hw, Way.has_mono hh le⟩, hv⟩

theorem TRel.ways_ne {kid : Key → Option Nat} {hp : Nat → Option Path} {t : Target} {T : ATarget}
    (h : TRel kid hp t T) :
    T.ways ≠ [] := by
  obtain ⟨⟨w, hw, _⟩, _⟩ := h
  intro e; rw [e] at hw; cases hw

/-! ## Ways within ways -/

theorem APath.within_refl (a : APath) : a.within a = true := by
  unfold APath.within
  split <;> simp_all [List.isPrefixOf_iff_prefix]

theorem APath.within_trans {a b c : APath} (h1 : a.within b = true) (h2 : b.within c = true) :
    a.within c = true := by
  unfold APath.within at *
  split at h2
  · rename_i ec
    simp only [Bool.and_eq_true, beq_iff_eq] at h2
    have eb : b.exact = true := h2.1
    simp only [eb, ite_true, Bool.and_eq_true, beq_iff_eq] at h1
    simp [ec, h1.1, h1.2, h2.2]
  · rename_i ec
    simp only [ec, Bool.false_eq_true, ite_false, Bool.and_eq_true, beq_iff_eq,
      List.isPrefixOf_iff_prefix] at h2 ⊢
    split at h1
    · simp only [Bool.and_eq_true, beq_iff_eq] at h1
      rw [h1.2]; exact h2
    · simp only [Bool.and_eq_true, beq_iff_eq, List.isPrefixOf_iff_prefix] at h1
      exact ⟨h1.1.trans h2.1, h2.2.trans h1.2⟩

/-! ## The loans of a chain

Where a loan was made and the loans it was made through are not facts about the machine:
the read rules use them, and the proof only needs that a way that stands for another keeps
them, so that `Way.within` stays an order. -/

/-- The entry `m` of a chain stands for the entry `l`. -/
def Link.Under (l m : Link) : Prop :=
  m.site = l.site ∧ l.path.within m.path = true ∧ (m.rel = none ∨ m.rel = l.rel)

theorem chainCovers_iff {ch : List Link} {l : Link} :
    chainCovers ch l = true ↔ ∃ m ∈ ch, Link.Under l m := by
  simp [chainCovers, Link.Under, Bool.and_eq_true, Bool.or_eq_true, Option.isNone_iff_eq_none,
    beq_iff_eq, and_assoc]

theorem Link.under_refl (l : Link) : Link.Under l l := ⟨rfl, APath.within_refl _, Or.inr rfl⟩

theorem chainCovers_self {ch : List Link} {l : Link} (h : l ∈ ch) : chainCovers ch l = true :=
  chainCovers_iff.mpr ⟨l, h, Link.under_refl l⟩

theorem Link.under_trans {a b c : Link} (h1 : Link.Under a b) (h2 : Link.Under b c) : Link.Under a c := by
  obtain ⟨s1, p1, r1⟩ := h1
  obtain ⟨s2, p2, r2⟩ := h2
  refine ⟨s2.trans s1, APath.within_trans p1 p2, ?_⟩
  rcases r2 with h | h
  · exact Or.inl h
  · rcases r1 with h' | h'
    · exact Or.inl (h.trans h')
    · exact Or.inr (h.trans h')

theorem chainCovers_mono {a b : List Link} {l : Link} (h : chainCovers a l = true)
    (hab : ∀ m ∈ a, chainCovers b m = true) : chainCovers b l = true := by
  obtain ⟨m, hm, hlm⟩ := chainCovers_iff.mp h
  obtain ⟨m', hm', hmm⟩ := chainCovers_iff.mp (hab m hm)
  exact chainCovers_iff.mpr ⟨m', hm', Link.under_trans hlm hmm⟩

theorem commonStart_prefix (a b : List Step) : commonStart a b <+: a ∧ commonStart a b <+: b := by
  induction a generalizing b with
  | nil => simp [commonStart]
  | cons x xs ih =>
    cases b with
    | nil => simp [commonStart]
    | cons y ys =>
      simp only [commonStart]
      split
      · rename_i h
        have e : x = y := by simpa using h
        subst e
        obtain ⟨h1, h2⟩ := ih ys
        exact ⟨List.cons_prefix_cons.mpr ⟨rfl, h1⟩, List.cons_prefix_cons.mpr ⟨rfl, h2⟩⟩
      · simp

theorem joinPlace_within {p q r : APath} (h : joinPlace p q = some r) :
    p.within r = true ∧ q.within r = true := by
  unfold joinPlace at h
  split at h
  · rename_i e
    cases h
    have e' : p = q := by simpa using e
    subst e'
    exact ⟨APath.within_refl _, APath.within_refl _⟩
  · split at h
    · rename_i _ hr
      cases h
      have hr' : p.path.root = q.path.root := by simpa using hr
      obtain ⟨c1, c2⟩ := commonStart_prefix p.path.steps q.path.steps
      simp only [APath.within, Bool.false_eq_true, ite_false, Bool.and_eq_true, beq_iff_eq,
        List.isPrefixOf_iff_prefix]
      exact ⟨⟨trivial, c1⟩, ⟨hr'.symm, c2⟩⟩
    · cases h

theorem Link.merge_under (e m : Link) : Link.Under m (e.merge m) := by
  unfold Link.merge
  split
  · split
    · rename_i q hq
      refine ⟨rfl, (joinPlace_within hq).1, ?_⟩
      by_cases hr : m.rel == e.rel <;> simp [hr]
    · exact Link.under_refl m
  · exact Link.under_refl m

theorem Link.merge_takes {e m : Link} {q : APath} (hs : m.site = e.site)
    (hq : joinPlace m.path e.path = some q) : Link.Under e (e.merge m) := by
  unfold Link.merge
  rw [ifPos (beq_iff_eq.mpr hs), hq]
  refine ⟨hs, (joinPlace_within hq).2, ?_⟩
  by_cases hr : m.rel == e.rel
  · have : m.rel = e.rel := beq_iff_eq.mp hr
    simp [this]
  · simp [hr]

theorem addChain_covers (acc : List Link) (e : Link) :
    chainCovers (addChain acc e) e = true ∧ ∀ l ∈ acc, chainCovers (addChain acc e) l = true := by
  unfold addChain
  split
  · rename_i h
    obtain ⟨m, hm, hme⟩ := List.any_eq_true.mp h
    simp only [Bool.and_eq_true, beq_iff_eq, Option.isSome_iff_exists] at hme
    obtain ⟨hs, q, hq⟩ := hme
    exact ⟨chainCovers_iff.mpr ⟨e.merge m, List.mem_map.mpr ⟨m, hm, rfl⟩, Link.merge_takes hs hq⟩,
      fun l hl => chainCovers_iff.mpr ⟨e.merge l, List.mem_map.mpr ⟨l, hl, rfl⟩, Link.merge_under e l⟩⟩
  · exact ⟨chainCovers_self (by simp), fun l hl => chainCovers_self (by simp [hl])⟩

theorem joinChains_covers (a b : List Link) :
    (∀ l ∈ a, chainCovers (joinChains a b) l = true) ∧ ∀ l ∈ b, chainCovers (joinChains a b) l = true := by
  unfold joinChains
  induction b generalizing a with
  | nil => exact ⟨fun l hl => chainCovers_self hl, by simp⟩
  | cons e es ih =>
    simp only [List.foldl_cons]
    obtain ⟨i1, i2⟩ := ih (addChain a e)
    obtain ⟨c1, c2⟩ := addChain_covers a e
    refine ⟨fun l hl => chainCovers_mono (c2 l hl) i1, fun l hl => ?_⟩
    rcases List.mem_cons.mp hl with rfl | hl
    · exact chainCovers_mono c1 i1
    · exact i2 l hl

theorem union_keeps {α : Type} [BEq α] [LawfulBEq α] (xs ys : List α) :
    (∀ x ∈ xs, x ∈ union xs ys) ∧ ∀ y ∈ ys, y ∈ union xs ys := by
  unfold union
  induction ys generalizing xs with
  | nil => simp
  | cons y ys ih =>
    simp only [List.foldl_cons]
    split
    · rename_i h
      obtain ⟨i1, i2⟩ := ih xs
      refine ⟨i1, fun z hz => ?_⟩
      rcases List.mem_cons.mp hz with rfl | hz
      · exact i1 _ (by simpa using h)
      · exact i2 z hz
    · obtain ⟨i1, i2⟩ := ih (xs ++ [y])
      refine ⟨fun x hx => i1 x (by simp [hx]), fun z hz => ?_⟩
      rcases List.mem_cons.mp hz with rfl | hz
      · exact i1 _ (by simp)
      · exact i2 z hz

/-! ## One way standing for another -/

theorem Way.within_iff {a b : Way} : a.within b = true ↔
    (a.path.within b.path = true ∧ (∀ k ∈ b.through, k ∈ a.through) ∧ (b.rel = none ∨ b.rel = a.rel)) ∧
      ((∀ x ∈ a.sites, x ∈ b.sites) ∧ (∀ l ∈ a.chain, chainCovers b.chain l = true) ∧
        (a.inner = true ∨ b.inner = false)) := by
  simp only [Way.within, Bool.and_eq_true, List.all_eq_true, List.contains_iff_mem, Bool.or_eq_true,
    Option.isNone_iff_eq_none, beq_iff_eq, Bool.not_eq_true', and_assoc]

theorem Way.within_refl (w : Way) : w.within w = true :=
  Way.within_iff.mpr ⟨⟨APath.within_refl _, fun _ h => h, Or.inr rfl⟩, fun _ h => h,
    fun _ h => chainCovers_self h, by cases w.inner <;> simp⟩

theorem Way.within_trans {a b c : Way} (h1 : a.within b = true) (h2 : b.within c = true) :
    a.within c = true := by
  obtain ⟨⟨p1, t1, r1⟩, s1, c1, i1⟩ := Way.within_iff.mp h1
  obtain ⟨⟨p2, t2, r2⟩, s2, c2, i2⟩ := Way.within_iff.mp h2
  refine Way.within_iff.mpr ⟨⟨APath.within_trans p1 p2, fun k hk => t1 k (t2 k hk), ?_⟩,
    fun x hx => s2 x (s1 x hx), fun l hl => chainCovers_mono (c1 l hl) c2, ?_⟩
  · rcases r2 with h | h
    · exact Or.inl h
    · rcases r1 with h' | h'
      · exact Or.inl (h.trans h')
      · exact Or.inr (h.trans h')
  · rcases i2 with h | h
    · rcases i1 with h' | h'
      · exact Or.inl h'
      · rw [h] at h'; cases h'
    · exact Or.inr h

theorem Way.within_has {kid : Key → Option Nat} {hp : Nat → Option Path} {a b : Way} {L : Loan}
    (w : a.within b = true) (h : a.has kid hp L) : b.has kid hp L := by
  obtain ⟨⟨p, t, r⟩, -⟩ := Way.within_iff.mp w
  refine ⟨APath.within_has p h.1, fun k hk id e => h.2.1 k (t k hk) id e, ?_⟩
  intro d xs hr
  rcases r with hn | he
  · rw [hn] at hr; cases hr
  · exact h.2.2 d xs (he.symm.trans hr)

theorem Way.within_absorb (v w : Way) : v.within (v.absorb w) = true :=
  Way.within_iff.mpr ⟨⟨APath.within_refl _, fun _ h => h, Or.inr rfl⟩,
    fun x hx => (union_keeps _ _).1 x hx, fun l hl => (joinChains_covers _ _).1 l hl,
    by simp only [Checker.Way.absorb]; cases v.inner <;> simp⟩

theorem Way.within_absorb_core {v w : Way} (h : v.sameCore w = true) :
    w.within (v.absorb w) = true := by
  simp only [Way.sameCore, Bool.and_eq_true, beq_iff_eq] at h
  obtain ⟨⟨hp, ht⟩, hr⟩ := h
  refine Way.within_iff.mpr ⟨⟨?_, ?_, Or.inr ?_⟩, fun x hx => (union_keeps _ _).2 x hx,
    fun l hl => (joinChains_covers _ _).2 l hl, ?_⟩
  · show w.path.within v.path = true
    rw [hp]; exact APath.within_refl _
  · intro k hk
    show k ∈ w.through
    rw [← ht]; exact hk
  · exact hr
  · simp only [Checker.Way.absorb]; cases w.inner <;> simp

/-! ## Normalizing a list of ways keeps every way -/

theorem addWay_keeps (acc : List Way) (w : Way) :
    (∃ v ∈ addWay acc w, w.within v = true) ∧
      ∀ u ∈ acc, ∃ v ∈ addWay acc w, u.within v = true := by
  unfold addWay
  split
  · rename_i h
    obtain ⟨v, hv, hw⟩ := List.any_eq_true.mp h
    exact ⟨⟨v, hv, hw⟩, fun u hu => ⟨u, hu, Way.within_refl u⟩⟩
  · split
    · rename_i _ h
      obtain ⟨v, hv, hvw⟩ := List.any_eq_true.mp h
      refine ⟨⟨v.absorb w, List.mem_map.mpr ⟨v, hv, by simp [hvw]⟩, Way.within_absorb_core hvw⟩,
        fun u hu => ?_⟩
      by_cases hu' : u.sameCore w = true
      · exact ⟨u.absorb w, List.mem_map.mpr ⟨u, hu, by simp [hu']⟩, Way.within_absorb u w⟩
      · exact ⟨u, List.mem_map.mpr ⟨u, hu, by simp [hu']⟩, Way.within_refl u⟩
    · refine ⟨⟨w, by simp, Way.within_refl w⟩, fun u hu => ?_⟩
      by_cases hu' : u.within w = true
      · exact ⟨w, by simp, hu'⟩
      · exact ⟨u, by simp [hu, hu'], Way.within_refl u⟩

theorem foldl_addWay_keeps (ws acc : List Way) :
    ∀ u ∈ acc ++ ws, ∃ v ∈ ws.foldl addWay acc, u.within v = true := by
  induction ws generalizing acc with
  | nil => intro u hu; exact ⟨u, by simpa using hu, Way.within_refl u⟩
  | cons w ws ih =>
    intro u hu
    simp only [List.foldl_cons]
    have k := addWay_keeps acc w
    rcases List.mem_append.mp hu with hu | hu
    · obtain ⟨v, hv, huv⟩ := k.2 u hu
      obtain ⟨v', hv', hvv⟩ := ih (addWay acc w) v (List.mem_append_left _ hv)
      exact ⟨v', hv', Way.within_trans huv hvv⟩
    · rcases List.mem_cons.mp hu with rfl | hu
      · obtain ⟨v, hv, huv⟩ := k.1
        obtain ⟨v', hv', hvv⟩ := ih (addWay acc u) v (List.mem_append_left _ hv)
        exact ⟨v', hv', Way.within_trans huv hvv⟩
      · exact ih (addWay acc w) u (List.mem_append_right _ hu)

theorem foldl_commonStart_prefix (rest : List Way) (init : List Step) :
    rest.foldl (fun acc v => commonStart acc v.path.path.steps) init <+: init ∧
      ∀ v ∈ rest, rest.foldl (fun acc v => commonStart acc v.path.path.steps) init <+: v.path.path.steps := by
  induction rest generalizing init with
  | nil => simp
  | cons v vs ih =>
    simp only [List.foldl_cons, List.mem_cons]
    obtain ⟨h1, h2⟩ := ih (commonStart init v.path.path.steps)
    obtain ⟨c1, c2⟩ := commonStart_prefix init v.path.path.steps
    refine ⟨h1.trans c1, fun u hu => ?_⟩
    rcases hu with rfl | hu
    · exact h1.trans c2
    · exact h2 u hu

theorem foldl_through_sub (rest : List Way) (init : List Key) :
    (∀ k ∈ rest.foldl (fun acc v => acc.filter v.through.contains) init, k ∈ init) ∧
      ∀ v ∈ rest, ∀ k ∈ rest.foldl (fun acc v => acc.filter v.through.contains) init, k ∈ v.through := by
  induction rest generalizing init with
  | nil => simp
  | cons v vs ih =>
    simp only [List.foldl_cons, List.mem_cons]
    obtain ⟨h1, h2⟩ := ih (init.filter v.through.contains)
    refine ⟨fun k hk => (List.mem_filter.mp (h1 k hk)).1, fun u hu k hk => ?_⟩
    rcases hu with rfl | hu
    · have := (List.mem_filter.mp (h1 k hk)).2
      simpa using this
    · exact h2 u hu k hk

theorem foldl_union_keeps (rest : List Way) (init : List Site) :
    (∀ s ∈ init, s ∈ rest.foldl (fun acc v => union acc v.sites) init) ∧
      ∀ v ∈ rest, ∀ s ∈ v.sites, s ∈ rest.foldl (fun acc v => union acc v.sites) init := by
  induction rest generalizing init with
  | nil => simp
  | cons v vs ih =>
    simp only [List.foldl_cons, List.mem_cons]
    obtain ⟨h1, h2⟩ := ih (union init v.sites)
    obtain ⟨u1, u2⟩ := union_keeps init v.sites
    refine ⟨fun s hs => h1 s (u1 s hs), fun u hu s hs => ?_⟩
    rcases hu with rfl | hu
    · exact h1 s (u2 s hs)
    · exact h2 u hu s hs

theorem foldl_joinChains_keeps (rest : List Way) (init : List Link) :
    (∀ l ∈ init, chainCovers (rest.foldl (fun acc v => joinChains acc v.chain) init) l = true) ∧
      ∀ v ∈ rest, ∀ l ∈ v.chain,
        chainCovers (rest.foldl (fun acc v => joinChains acc v.chain) init) l = true := by
  induction rest generalizing init with
  | nil => exact ⟨fun l hl => chainCovers_self hl, by simp⟩
  | cons v vs ih =>
    simp only [List.foldl_cons, List.mem_cons]
    obtain ⟨h1, h2⟩ := ih (joinChains init v.chain)
    obtain ⟨j1, j2⟩ := joinChains_covers init v.chain
    refine ⟨fun l hl => chainCovers_mono (j1 l hl) h1, fun u hu l hl => ?_⟩
    rcases hu with rfl | hu
    · exact chainCovers_mono (j2 l hl) h1
    · exact h2 u hu l hl

theorem normalize_keeps (ws : List Way) : ∀ w ∈ ws, ∃ v ∈ normalize ws, w.within v = true := by
  intro w hw
  obtain ⟨u, hu, hwu⟩ := foldl_addWay_keeps ws [] w (by simpa using hw)
  unfold normalize
  simp only []
  split
  · exact ⟨u, hu, hwu⟩
  · -- Cut back to the start the places of each group have in common.
    let kept := ws.foldl addWay []
    have hr : u.group ∈ kept.foldl (fun acc w => if acc.contains w.group then acc else acc ++ [w.group]) [] := by
      have gen : ∀ (l : List Way) (acc : List (Nat × Option (Key × List Step))), (∀ r ∈ acc, r ∈ l.foldl (fun acc w => if acc.contains w.group then acc else acc ++ [w.group]) acc) ∧
          ∀ x ∈ l, x.group ∈ l.foldl (fun acc w => if acc.contains w.group then acc else acc ++ [w.group]) acc := by
        intro l
        induction l with
        | nil => intro acc; simp
        | cons x xs ih =>
          intro acc
          simp only [List.foldl_cons, List.mem_cons]
          split
          · rename_i hc
            obtain ⟨a1, a2⟩ := ih acc
            refine ⟨a1, fun y hy => ?_⟩
            rcases hy with rfl | hy
            · exact a1 _ (by simpa using hc)
            · exact a2 y hy
          · obtain ⟨a1, a2⟩ := ih (acc ++ [x.group])
            refine ⟨fun r hr => a1 r (by simp [hr]), fun y hy => ?_⟩
            rcases hy with rfl | hy
            · exact a1 _ (by simp)
            · exact a2 y hy
      exact (gen kept []).2 u hu
    refine ⟨_, List.mem_map.mpr ⟨u.group, hr, rfl⟩, ?_⟩
    have hm : u ∈ kept.filter (·.group == u.group) :=
      List.mem_filter.mpr ⟨hu, by simp⟩
    revert hm
    generalize kept.filter (·.group == u.group) = mine
    intro hm
    cases mine with
    | nil => simp at hm
    | cons x rest =>
      simp only []
      obtain ⟨p1, p2⟩ := foldl_commonStart_prefix rest x.path.path.steps
      obtain ⟨t1, t2⟩ := foldl_through_sub rest x.through
      have hpre : rest.foldl (fun acc v => commonStart acc v.path.path.steps) x.path.path.steps <+: u.path.path.steps := by
        rcases List.mem_cons.mp hm with rfl | hm
        · exact p1
        · exact p2 u hm
      have hthr : ∀ k ∈ rest.foldl (fun acc v => acc.filter v.through.contains) x.through, k ∈ u.through := by
        rcases List.mem_cons.mp hm with rfl | hm
        · exact t1
        · exact t2 u hm
      have hrel : (if rest.all (·.rel == x.rel) then x.rel else none) = none ∨
          (if rest.all (·.rel == x.rel) then x.rel else none) = u.rel := by
        split
        · rename_i hall
          rcases List.mem_cons.mp hm with rfl | hm
          · exact Or.inr rfl
          · have := List.all_eq_true.mp hall u hm
            simp only [beq_iff_eq] at this
            exact Or.inr this.symm
        · exact Or.inl rfl
      obtain ⟨s1, s2⟩ := foldl_union_keeps rest x.sites
      obtain ⟨c1, c2⟩ := foldl_joinChains_keeps rest x.chain
      have hsites : ∀ s ∈ u.sites, s ∈ rest.foldl (fun acc v => union acc v.sites) x.sites := by
        rcases List.mem_cons.mp hm with rfl | hm
        · exact s1
        · exact s2 u hm
      have hchain : ∀ l ∈ u.chain,
          chainCovers (rest.foldl (fun acc v => joinChains acc v.chain) x.chain) l = true := by
        rcases List.mem_cons.mp hm with rfl | hm
        · exact c1
        · exact c2 u hm
      have hinner : u.inner = true ∨ (x.inner && rest.all (·.inner)) = false := by
        cases hi : u.inner
        · right
          rcases List.mem_cons.mp hm with rfl | hm
          · simp [hi]
          · cases hr : rest.all (·.inner)
            · simp
            · have := List.all_eq_true.mp hr u hm
              rw [hi] at this; cases this
        · exact Or.inl rfl
      refine Way.within_trans hwu (Way.within_iff.mpr ⟨⟨?_, hthr, hrel⟩, hsites, hchain, hinner⟩)
      simp only [APath.within, Bool.false_eq_true, ite_false, Bool.and_eq_true, beq_iff_eq,
        List.isPrefixOf_iff_prefix]
      exact ⟨by simp [Way.group], hpre⟩

/-! ## A summary that stands for more -/

theorem ALoan.le_has {kid : Key → Option Nat} {hp : Nat → Option Path} {A B : ALoan} {L : Loan}
    (le : A.le B = true) (h : A.has kid hp L) : B.has kid hp L := by
  simp only [ALoan.le, Bool.and_eq_true, List.all_eq_true, List.any_eq_true, Bool.or_eq_true,
    Bool.not_eq_true'] at le
  obtain ⟨⟨⟨hw, _⟩, hs⟩, hh⟩ := le
  obtain ⟨⟨w, hwA, hwh⟩, h2, h3⟩ := h
  obtain ⟨v, hv, hwv⟩ := hw w hwA
  refine ⟨⟨v, hv, Way.within_has hwv hwh⟩, fun e => ?_, fun e => ?_⟩
  · rcases hs with hs | hs
    · rw [h2 e] at hs; cases hs
    · exact hs
  · rcases hh with hh | hh
    · rw [e] at hh; cases hh
    · exact h3 hh

theorem AState.le_facts {a b : AState} (le : a.le b = true) :
    (∀ e ∈ a.empty, e ∈ b.empty) ∧ (∀ A ∈ a.loans, ∃ B ∈ b.loans, B.key = A.key) ∧
      (∀ B ∈ b.loans, (match a.loans.find? (·.key == B.key) with
        | some A => A.le B
        | none => B.absent) = true) ∧
      ∀ x ∈ b.apart, isApart a.apart x.1 x.2 = true := by
  simp only [AState.le, Bool.and_eq_true, List.all_eq_true, List.contains_iff_mem,
    List.any_eq_true, beq_iff_eq] at le
  obtain ⟨⟨⟨h1, h4⟩, h2⟩, h3⟩ := le
  exact ⟨h1, h2, h3, fun x hx => h4 x hx⟩

theorem Rel.mono {ρ : Temps} {s : State} {a b : AState} (r : Rel ρ s a) (le : a.le b = true) :
    Rel ρ s b := by
  obtain ⟨le1, le2, le3, le4⟩ := AState.le_facts le
  -- The first entry of a key in `a`, where the machine has a loan for the key.
  have first : ∀ B ∈ b.loans, ∀ L, keyLoan s ρ B.key = some L →
      ∃ A, a.loans.find? (·.key == B.key) = some A ∧ A ∈ a.loans ∧ A.key = B.key := by
    intro B _ L hL
    obtain ⟨A, hA, hk⟩ := r.entry _ _ hL
    cases e : a.loans.find? (·.key == B.key) with
    | none =>
      have := List.find?_eq_none.mp e A hA
      simp [hk] at this
    | some A' =>
      refine ⟨A', rfl, List.mem_of_find?_eq_some e, ?_⟩
      simpa using List.find?_some e
  refine ⟨fun e he => le1 e (r.empty e he), ?_, ?_, ?_, r.fresh,
    fun x hx p q hp hq => r.keptApart (le4 x hx) hp hq⟩
  · intro B hB L hL
    obtain ⟨A, hf, hA, hk⟩ := first B hB L hL
    have h3 := le3 B hB
    rw [hf] at h3
    rw [← hk] at hL
    exact ALoan.le_has h3 (r.loans A hA L hL)
  · intro B hB hab
    have h3 := le3 B hB
    split at h3
    · rename_i A hf
      have hA := List.mem_of_find?_eq_some hf
      have hk : A.key = B.key := by simpa using List.find?_some hf
      simp only [ALoan.le, Bool.and_eq_true, Bool.or_eq_true, Bool.not_eq_true'] at h3
      have : A.absent = false := by
        rcases h3.1.1.2 with h | h
        · exact h
        · rw [hab] at h; cases h
      obtain ⟨L, hL⟩ := r.present A hA this
      exact ⟨L, hk ▸ hL⟩
    · rw [hab] at h3; cases h3
  · intro k L hL
    obtain ⟨A, hA, hk⟩ := r.entry k L hL
    obtain ⟨B, hB, hBk⟩ := le2 A hA
    exact ⟨B, hB, hBk.trans hk⟩

/-! ## The start of a run -/

theorem keyLoan_initial {f : Func} {d : Nat} {L : Loan}
    (h : keyLoan (initial f) noTemps (.holder d) = some L) :
    L = Loan.make d (some d) { root := d, steps := [] } false [] ∧
      d ∈ (List.range f.locals.size).filter (fun i =>
        ((f.locals[i]?).map (·.kind == .param)).getD false && ((f.locals[i]?).map borrows).getD false) := by
  simp only [keyLoan, initial, List.find?_map] at h
  obtain ⟨i, hi, he⟩ := Option.map_eq_some_iff.mp h
  have hp := List.find?_some hi
  simp only [Function.comp, Loan.make, beq_iff_eq, Option.some.injEq] at hp
  subst hp
  exact ⟨he.symm, List.mem_of_find?_eq_some hi⟩

theorem Rel.start (f : Func) : Rel noTemps (initial f) (start f) := by
  refine ⟨fun e he => ?_, ?_, ?_, ?_, ?_, fun x hx => by simp [Checker.start] at hx⟩
  · simpa [initial, Checker.start] using he
  · intro A hA L hL
    simp only [Checker.start, List.mem_map] at hA
    obtain ⟨i, _, rfl⟩ := hA
    obtain ⟨rfl, _⟩ := keyLoan_initial hL
    refine ⟨⟨_, List.mem_singleton_self _, ?_, ?_, ?_⟩, ?_, ?_⟩
    · exact APath.has_of_exact rfl
    · simp
    · simp
    · simp [Loan.make]
    · simp
  · intro A hA _
    simp only [Checker.start, List.mem_map] at hA
    obtain ⟨i, hi, rfl⟩ := hA
    refine ⟨Loan.make i (some i) { root := i, steps := [] } false [], ?_⟩
    simp only [keyLoan, initial, List.find?_map, Function.comp_def, Loan.make]
    generalize List.filter _ (List.range f.locals.size) = l at hi ⊢
    have hs : (l.find? fun x => some x == some i).isSome := List.find?_isSome.mpr ⟨i, hi, by simp⟩
    obtain ⟨j, hj⟩ := Option.isSome_iff_exists.mp hs
    have hp := List.find?_some hj
    simp only [beq_iff_eq, Option.some.injEq] at hp
    subst hp
    rw [hj]; rfl
  · intro k L hL
    cases k with
    | holder d =>
      obtain ⟨_, hd⟩ := keyLoan_initial hL
      exact ⟨_, List.mem_map.mpr ⟨d, hd, rfl⟩, rfl⟩
    | temp i => simp [keyLoan, noTemps] at hL
  · intro L hL
    simp only [initial, List.mem_map, List.mem_filter, List.mem_range] at hL
    obtain ⟨i, ⟨hi, _⟩, rfl⟩ := hL
    exact hi

/-! ## Places surely apart -/

/-- The place `P` is the place of the loan the local `x.1` holds, followed by the steps `x.2`. -/
def Anchored (s : State) (P : Path) (x : Nat × List Step) : Prop :=
  ∃ p, pathOf s x.1 = some p ∧ P = { root := p.root, steps := p.steps ++ x.2 }

theorem relOf_anchored {ρ : Temps} {s : State} {a : AState} (r : Rel ρ s a) {d d' : Nat}
    {zs xs : List Step} {P : Path} (h : relOf a d = some (d', zs))
    (ha : Anchored s P (d, xs)) : Anchored s P (d', zs ++ xs) := by
  obtain ⟨p, hp, hP⟩ := ha
  unfold relOf at h
  split at h
  · rename_i A hf
    have hA := List.mem_of_find?_eq_some hf
    have hk : A.key = .holder d := by simpa using List.find?_some hf
    split at h
    · rename_i w ws hws
      split at h
      · rename_i d1 zs1 hr
        split at h
        · rename_i hall
          cases h
          rw [pathOf_holder s ρ] at hp
          obtain ⟨L, hL, rfl⟩ := Option.map_eq_some_iff.mp hp
          obtain ⟨⟨w0, hw0, _, _, hwr⟩, _, _⟩ := r.loans A hA L (hk ▸ hL)
          have e0 : w0.rel = w.rel := by
            rw [hws] at hw0
            rcases List.mem_cons.mp hw0 with rfl | hw0
            · rfl
            · simpa using List.all_eq_true.mp hall w0 hw0
          obtain ⟨p', hp', hL'⟩ := hwr _ _ (e0.trans hr)
          refine ⟨p', hp', ?_⟩
          rw [hP, hL']
          simp [List.append_assoc]
        · cases h
      · cases h
    · cases h
  · cases h

theorem liftRels_anchored {ρ : Temps} {s : State} {a : AState} (r : Rel ρ s a) {P : Path} :
    ∀ (n : Nat) (rs : List (Nat × List Step)), (∀ x ∈ rs, Anchored s P x) →
      ∀ x ∈ liftRels a n rs, Anchored s P x
  | 0, rs, h => by
    intro x hx
    exact h x hx
  | n + 1, rs, h => by
    intro x hx
    simp only [liftRels] at hx
    split at hx
    · exact h x hx
    · rcases List.mem_append.mp hx with hx | hx
      · exact h x hx
      · refine liftRels_anchored r n _ ?_ x hx
        intro y hy
        obtain ⟨⟨d, xs⟩, hm, hy⟩ := List.mem_filterMap.mp hy
        obtain ⟨⟨d', zs⟩, hrel, rfl⟩ := Option.map_eq_some_iff.mp hy
        exact relOf_anchored r hrel (h _ hm)

/-- Every local `anchors` finds for a way that stands for a loan holds a loan the place of that
loan is known relative to. -/
theorem Way.anchors_anchored {ρ : Temps} {s : State} {a : AState} (r : Rel ρ s a)
    {kid : Key → Option Nat} {k : Option Key} {w : Way} {L : Loan} (h : w.has kid (pathOf s) L)
    (hown : ∀ e, k = some (.holder e) → pathOf s e = some L.path) :
    ∀ x ∈ anchors a k w, Anchored s L.path x := by
  unfold anchors
  dsimp only
  apply liftRels_anchored r
  intro x hx
  rcases List.mem_append.mp hx with hx | hx
  · rcases k with _ | (e | _)
    · simp at hx
    · simp only [List.mem_singleton] at hx
      subst hx
      exact ⟨L.path, hown e rfl, by simp⟩
    · simp at hx
  · split at hx
    · rename_i d xs hr
      simp only [List.mem_singleton] at hx
      subst hx
      exact h.2.2 d xs hr
    · simp at hx

/-- Ways that `surelyApart` keeps apart reach places that do not overlap. -/
theorem surelyApart_sound {ρ : Temps} {s : State} {a : AState} (r : Rel ρ s a) {k : Key}
    {lw tw : Way} {P Q : Path}
    (hl : ∀ x ∈ anchors a (some k) lw, Anchored s P x)
    (ht : ∀ x ∈ anchors a none tw, Anchored s Q x)
    (h : surelyApart a k lw tw = true) : P.overlaps Q = false := by
  unfold surelyApart at h
  obtain ⟨⟨d, xs⟩, hx, h⟩ := List.any_eq_true.mp h
  obtain ⟨⟨d', ys⟩, hy, h⟩ := List.any_eq_true.mp h
  obtain ⟨q, hq, rfl⟩ := ht _ hx
  obtain ⟨p, hp, rfl⟩ := hl _ hy
  simp only [Bool.or_eq_true, Bool.and_eq_true, beq_iff_eq, Bool.not_eq_true'] at h
  rcases h with ⟨rfl, hno⟩ | hap
  · simp only at hp hq
    rw [hp] at hq
    cases hq
    simp only [Path.overlaps, beq_self_eq_true, Bool.true_and, overlapSteps_common]
    rw [overlapSteps_comm]; exact hno
  · cases e : Path.overlaps { root := p.root, steps := p.steps ++ ys } { root := q.root, steps := q.steps ++ xs }
    · rfl
    · have := Path.overlaps_extend e
      rw [Path.overlaps_comm, r.keptApart hap hq hp] at this
      cases this

end CbModel.Proof
