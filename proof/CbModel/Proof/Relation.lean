import CbModel.Proof.Paths

/-!
# The relation between the machine and the checker

When a summary of the checker stands for a state of the machine. Every key of the checker
names a loan of the machine: a local names the first loan it holds, and an argument of a call
names the loan made for it, by its id, which `ρ` gives. Each entry of the summary stands for
the loan its key names, every place that holds no value is listed, and every loan of the
machine that a key names has an entry.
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

theorem Way.within_refl (w : Way) : w.within w = true := by
  simp [Way.within, APath.within_refl]

theorem Way.within_trans {a b c : Way} (h1 : a.within b = true) (h2 : b.within c = true) :
    a.within c = true := by
  simp only [Way.within, Bool.and_eq_true, List.all_eq_true, List.contains_iff_mem, Bool.or_eq_true,
    Option.isNone_iff_eq_none, beq_iff_eq] at *
  refine ⟨⟨APath.within_trans h1.1.1 h2.1.1, fun k hk => h1.1.2 k (h2.1.2 k hk)⟩, ?_⟩
  rcases h2.2 with h | h
  · exact Or.inl h
  · rcases h1.2 with h' | h'
    · exact Or.inl (h.trans h')
    · exact Or.inr (h.trans h')

theorem Way.within_has {kid : Key → Option Nat} {hp : Nat → Option Path} {a b : Way} {L : Loan}
    (w : a.within b = true) (h : a.has kid hp L) : b.has kid hp L := by
  simp only [Way.within, Bool.and_eq_true, List.all_eq_true, List.contains_iff_mem, Bool.or_eq_true,
    Option.isNone_iff_eq_none, beq_iff_eq] at w
  refine ⟨APath.within_has w.1.1 h.1, fun k hk id e => h.2.1 k (w.1.2 k hk) id e, ?_⟩
  intro d xs hr
  rcases w.2 with hn | he
  · rw [hn] at hr; cases hr
  · exact h.2.2 d xs (he.symm.trans hr)

/-! ## Normalizing a list of ways keeps every way -/

theorem addWay_keeps (acc : List Way) (w : Way) :
    (∃ v ∈ addWay acc w, w.within v = true) ∧
      ∀ u ∈ acc, ∃ v ∈ addWay acc w, u.within v = true := by
  unfold addWay
  split
  · rename_i h
    obtain ⟨v, hv, hw⟩ := List.any_eq_true.mp h
    exact ⟨⟨v, hv, hw⟩, fun u hu => ⟨u, hu, Way.within_refl u⟩⟩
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
      have hrel : ((if rest.all (·.rel == x.rel) then x.rel else none).isNone ||
          (if rest.all (·.rel == x.rel) then x.rel else none) == u.rel) = true := by
        split
        · rename_i hall
          rcases List.mem_cons.mp hm with rfl | hm
          · simp
          · have := List.all_eq_true.mp hall u hm
            simp only [beq_iff_eq] at this
            simp [this]
        · simp
      refine Way.within_trans hwu ?_
      unfold Way.within
      rw [Bool.and_eq_true]
      refine ⟨?_, hrel⟩
      simp only [APath.within, Bool.false_eq_true, ite_false, Bool.and_eq_true, beq_iff_eq,
        List.isPrefixOf_iff_prefix, List.all_eq_true, List.contains_iff_mem]
      exact ⟨⟨by simp [Way.group], hpre⟩, hthr⟩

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
      ∀ B ∈ b.loans, (match a.loans.find? (·.key == B.key) with
        | some A => A.le B
        | none => B.absent) = true := by
  simp only [AState.le, Bool.and_eq_true, List.all_eq_true, List.contains_iff_mem,
    List.any_eq_true, beq_iff_eq] at le
  obtain ⟨⟨h1, h2⟩, h3⟩ := le
  exact ⟨h1, h2, h3⟩

theorem Rel.mono {ρ : Temps} {s : State} {a b : AState} (r : Rel ρ s a) (le : a.le b = true) :
    Rel ρ s b := by
  obtain ⟨le1, le2, le3⟩ := AState.le_facts le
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
  refine ⟨fun e he => le1 e (r.empty e he), ?_, ?_, ?_, r.fresh⟩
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
  refine ⟨fun e he => ?_, ?_, ?_, ?_, ?_⟩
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

end CbModel.Proof
