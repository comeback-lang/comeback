import CbModel.Proof.Places

/-!
# Statements: the checker's rules on statements follow the machine

A local that takes a new loan, the end of a local's scope, what an rvalue makes, where an
assignment puts it, and each kind of statement. Outside a call no loan is made for an
argument, so these hold for `noTemps`.
-/

namespace CbModel.Proof

open CbModel CbModel.Mir
open CbModel.Checker (Key APath Way ALoan AState Ctx AM ATarget Rule AMade)

set_option linter.unusedSimpArgs false

/-! ## Lists -/

theorem find?_filter_of_imp {α : Type} {l : List α} {p q : α → Bool}
    (h : ∀ x, p x = true → q x = true) : (l.filter q).find? p = l.find? p := by
  rw [List.find?_filter]
  congr 1
  funext x
  by_cases hp : p x = true
  · simp [hp, h x hp]
  · simp [hp]

theorem find?_filter_none {α : Type} {l : List α} {p q : α → Bool}
    (h : ∀ x, q x = true → p x = false) : (l.filter q).find? p = none := by
  rw [List.find?_eq_none]
  intro x hx
  have := h x (List.mem_filter.mp hx).2
  simp [this]

/-! ## Letting a loan go -/

theorem forget_has {k : Key} {kid kid' : Key → Option Nat} {hp hp' : Nat → Option Path} {A : ALoan}
    {L : Loan} (hk : ∀ k', k' ≠ k → kid' k' = kid k') (hh : ∀ d, Key.holder d ≠ k → hp' d = hp d)
    (h : A.has kid hp L) : (Checker.forget k A).has kid' hp' L := by
  obtain ⟨⟨w, hw, hwp, hwt, hwr⟩, h2, h3⟩ := h
  refine ⟨⟨{ w with through := w.through.filter (· != k), rel := w.rel.filter (·.1 != k),
                    sites := if w.rel.any (·.1 == k) then [] else w.sites,
                    chain := w.chain.filter fun m => !m.rel.any (·.1 == k) },
    List.mem_map.mpr ⟨w, hw, rfl⟩, hwp, ?_, ?_⟩, h2, h3⟩
  · intro k' hk' id hid
    have hne : k' ≠ k := by simpa using (List.mem_filter.mp hk').2
    exact hwt k' (List.mem_filter.mp hk').1 id (hk k' hne ▸ hid)
  · intro d xs hr
    cases h1 : w.rel with
    | none => simp [h1] at hr
    | some r1 =>
      simp only [h1, Option.filter] at hr
      split at hr
      · rename_i hne
        cases hr
        rw [hh d (by simpa using hne)]
        exact hwr d xs h1
      · cases hr

theorem pathOf_holder_eq {s s' : State} {d : Nat}
    (h : ∀ d', d' ≠ d → keyLoan s' noTemps (.holder d') = keyLoan s noTemps (.holder d')) :
    ∀ d', Key.holder d' ≠ .holder d → pathOf s' d' = pathOf s d' := by
  intro d' hd
  rw [pathOf_holder s' noTemps, pathOf_holder s noTemps, h d' (fun e => hd (e ▸ rfl))]

theorem kidOf_holder_eq {s s' : State} {d : Nat}
    (h : ∀ d', d' ≠ d → keyLoan s' noTemps (.holder d') = keyLoan s noTemps (.holder d')) :
    ∀ k, k ≠ .holder d → kidOf s' noTemps k = kidOf s noTemps k := by
  intro k hk
  cases k with
  | holder d' =>
    rw [kidOf_holder, kidOf_holder, h d' (fun e => hk (e ▸ rfl))]
  | temp i => rfl

/-- The machine's loans after a local lets its loan go, and the checker's. -/
theorem Rel.letGo' {s s' : State} {a a' : AState} {d : Nat} (r : Rel noTemps s a)
    (hl : s'.loans = s.loans.filter (·.holder != some d)) (hn : s.nextLoan ≤ s'.nextLoan)
    (he : ∀ e ∈ s'.empty, e ∈ a'.empty)
    (hl' : a'.loans = (a.loans.filter (·.key != .holder d)).map (Checker.forget (.holder d)))
    (ha : ∀ x ∈ a'.apart, x ∈ a.apart := by intro _ h; exact h) :
    Rel noTemps s' a' ∧ keyLoan s' noTemps (.holder d) = none ∧
      ∀ k, k ≠ .holder d → keyLoan s' noTemps k = keyLoan s noTemps k := by
  have hkd : keyLoan s' noTemps (.holder d) = none := by
    rw [keyLoan_holder, hl]
    exact find?_filter_none fun x hx => by simpa using hx
  have hko : ∀ k, k ≠ .holder d → keyLoan s' noTemps k = keyLoan s noTemps k := by
    intro k hk
    cases k with
    | holder d' =>
      rw [keyLoan_holder, keyLoan_holder, hl]
      apply find?_filter_of_imp
      intro x hx
      have : x.holder = some d' := by simpa using hx
      simp only [this, bne_iff_ne, ne_eq, Option.some.injEq]
      exact fun e => hk (e ▸ rfl)
    | temp i => rfl
  have hkid := kidOf_holder_eq (s := s) (s' := s') (d := d) fun d' hd' => hko _ fun e => hd' (by cases e; rfl)
  have hpath := pathOf_holder_eq (s := s) (s' := s') (d := d) fun d' hd' => hko _ fun e => hd' (by cases e; rfl)
  refine ⟨⟨he, ?_, ?_, ?_, ?_, ?_⟩, hkd, hko⟩
  · intro A' hA' L hL
    rw [hl'] at hA'
    obtain ⟨A, hA, rfl⟩ := List.mem_map.mp hA'
    have hAk : A.key ≠ .holder d := by simpa using (List.mem_filter.mp hA).2
    have hA1 := (List.mem_filter.mp hA).1
    simp only [Checker.forget] at hL
    rw [hko _ hAk] at hL
    exact forget_has hkid hpath (r.loans A hA1 L hL)
  · intro A' hA' hab
    rw [hl'] at hA'
    obtain ⟨A, hA, rfl⟩ := List.mem_map.mp hA'
    have hAk : A.key ≠ .holder d := by simpa using (List.mem_filter.mp hA).2
    obtain ⟨L, hL⟩ := r.present A (List.mem_filter.mp hA).1 hab
    exact ⟨L, by simp only [Checker.forget]; rw [hko _ hAk]; exact hL⟩
  · intro k L hL
    by_cases hk : k = .holder d
    · rw [hk, hkd] at hL; cases hL
    · rw [hko k hk] at hL
      obtain ⟨A, hA, hAk⟩ := r.entry k L hL
      refine ⟨Checker.forget (.holder d) A, ?_, hAk⟩
      rw [hl']
      exact List.mem_map_of_mem (List.mem_filter.mpr ⟨hA, by simp [hAk, hk]⟩)
  · intro L hL
    rw [hl] at hL
    exact Nat.lt_of_lt_of_le (r.fresh L (List.mem_filter.mp hL).1) hn
  · -- The local that let its loan go holds none, and the others hold the loans they held.
    have back : ∀ e p, pathOf s' e = some p → pathOf s e = some p := by
      intro e p hp
      by_cases he : e = d
      · subst he
        rw [pathOf_holder s' noTemps, hkd] at hp
        cases hp
      · rw [hpath e (fun h => he (by cases h; rfl))] at hp
        exact hp
    intro x hx p q hp hq
    exact r.apart x (ha x hx) p q (back _ _ hp) (back _ _ hq)

theorem Rel.letGo {s : State} {a : AState} {d : Nat} (r : Rel noTemps s a) :
    Rel noTemps { s with loans := s.loans.filter (·.holder != some d) }
      { a with loans := (a.loans.filter (·.key != .holder d)).map (Checker.forget (.holder d)) } ∧
    keyLoan { s with loans := s.loans.filter (·.holder != some d) } noTemps (.holder d) = none ∧
    ∀ k, k ≠ .holder d →
      keyLoan { s with loans := s.loans.filter (·.holder != some d) } noTemps k = keyLoan s noTemps k :=
  Rel.letGo' r rfl (Nat.le_refl _) r.empty rfl

/-! ## A local takes a new loan -/

theorem bind_sim {s : State} {a a' : AState} {d : Nat} {t : Target} {T : ATarget} {hold : Bool}
    {sp : Option Span} {u : Unit} (r : Rel noTemps s a) (ht : TRel (kidOf s noTemps) (pathOf s) t T)
    (h : (Checker.bind d T hold sp).run a = .ok (u, a')) :
    ∃ s', (bind d t hold).run s = .ok ((), s') ∧ Rel noTemps s' a' ∧ s'.block = s.block := by
  unfold Checker.bind at h
  simp only [AM.run_modify, Except.ok.injEq, Prod.mk.injEq] at h
  obtain ⟨-, rfl⟩ := h
  unfold bind
  refine ⟨_, rfl, ?_, rfl⟩
  -- The state with the old loan let go, before the new one is added.
  let s1 : State := { s with loans := s.loans.filter (·.holder != some d) }
  let a1 : AState := { a with loans := (a.loans.filter (·.key != .holder d)).map (Checker.forget (.holder d)) }
  obtain ⟨r1, hkd, hko⟩ := Rel.letGo (d := d) r
  let L' := Loan.make s.nextLoan (some d) t.path hold t.spared
  let s' : State := { s with loans := s.loans.filter (·.holder != some d) ++ [L'], nextLoan := s.nextLoan + 1 }
  have hk : ∀ k, keyLoan s' noTemps k = if k = .holder d then some L' else keyLoan s1 noTemps k := by
    intro k
    cases k with
    | holder d' =>
      simp only [keyLoan_holder, s', s1, List.find?_append]
      by_cases e : d' = d
      · subst e
        have := find?_filter_none (l := s.loans) (p := fun x : Loan => x.holder == some d')
          (q := fun x => x.holder != some d') fun x hx => by simpa using hx
        simp [this, L', Loan.make]
      · have : [L'].find? (·.holder == some d') = none := by
          simp [L', Loan.make, Ne.symm e]
        simp [this, e]
    | temp i => simp [keyLoan, noTemps]
  have hkid : ∀ k, k ≠ .holder d → kidOf s' noTemps k = kidOf s noTemps k := by
    intro k hk'
    cases k with
    | holder d' =>
      rw [kidOf_holder, kidOf_holder, hk, ifNeg hk', hko _ hk']
    | temp i => rfl
  have hpath : ∀ d', Key.holder d' ≠ .holder d → pathOf s' d' = pathOf s d' := by
    intro d' hd'
    rw [pathOf_holder s' noTemps, pathOf_holder s noTemps, hk, ifNeg hd', hko _ hd']
  have hkd' : kidOf s' noTemps (.holder d) = some s.nextLoan := by
    rw [kidOf_holder, hk, ifPos rfl]; rfl
  refine ⟨r.empty, ?_, ?_, ?_, ?_, ?_⟩
  · intro A' hA' L hL
    rcases List.mem_append.mp hA' with hA' | hA'
    · obtain ⟨A, hA, rfl⟩ := List.mem_map.mp hA'
      have hAk : A.key ≠ .holder d := by simpa using (List.mem_filter.mp hA).2
      simp only [Checker.forget] at hL
      rw [hk, ifNeg hAk, hko _ hAk] at hL
      exact forget_has hkid hpath (r.loans A (List.mem_filter.mp hA).1 L hL)
    · simp only [List.mem_singleton] at hA'
      subst hA'
      rw [hk, ifPos rfl] at hL
      cases hL
      obtain ⟨⟨tw, htw, htwp, htwt, htwr⟩, _⟩ := ht
      let tw' : Way := Way.rebind d (Checker.bindSite d sp) tw
      have hw' : tw'.has (kidOf s' noTemps) (pathOf s') L' := by
        refine ⟨htwp, ?_, ?_⟩
        · intro k hk' id hid
          have hne : k ≠ .holder d := by simpa using (List.mem_filter.mp hk').2
          exact htwt k (List.mem_filter.mp hk').1 id (hkid k hne ▸ hid)
        · intro d' xs hr
          cases h1 : tw.rel with
          | none => simp [tw', Checker.Way.rebind, h1] at hr
          | some r1 =>
            simp only [tw', Checker.Way.rebind, h1, Option.filter] at hr
            split at hr
            · rename_i hne
              cases hr
              obtain ⟨p, hp1, htp⟩ := htwr d' xs h1
              exact ⟨p, by rw [hpath d' (by simpa using hne)]; exact hp1, htp⟩
            · cases hr
      obtain ⟨v, hv, hwv⟩ := normalize_keeps (T.ways.map (Way.rebind d (Checker.bindSite d sp))) tw'
        (List.mem_map.mpr ⟨tw, htw, rfl⟩)
      exact ⟨⟨v, hv, Way.within_has hwv hw'⟩, fun e => by simp [L', Loan.make] at e, fun e => by
        simpa [L', Loan.make] using e⟩
  · intro A' hA' hab
    rcases List.mem_append.mp hA' with hA' | hA'
    · obtain ⟨L, hL⟩ := r1.present A' hA' hab
      have hAk : A'.key ≠ .holder d := by
        obtain ⟨A, hA, rfl⟩ := List.mem_map.mp hA'
        simpa [Checker.forget] using (List.mem_filter.mp hA).2
      exact ⟨L, by rw [hk, ifNeg hAk]; exact hL⟩
    · simp only [List.mem_singleton] at hA'
      subst hA'
      exact ⟨L', by rw [hk, ifPos rfl]⟩
  · intro k L hL
    by_cases e : k = .holder d
    · exact ⟨_, List.mem_append_right _ (List.mem_singleton_self _), e.symm⟩
    · rw [hk, ifNeg e] at hL
      obtain ⟨A, hA, hAk⟩ := r1.entry k L hL
      exact ⟨A, List.mem_append_left _ hA, hAk⟩
  · intro L hL
    rcases List.mem_append.mp hL with hL | hL
    · exact Nat.lt_succ_of_lt (r.fresh L (List.mem_filter.mp hL).1)
    · simp only [List.mem_singleton] at hL
      subst hL
      exact Nat.lt_succ_self _
  · rintro ⟨x1, x2⟩ hx p q hp hq
    rcases List.mem_append.mp hx with hx | hx
    · -- A pair kept: neither local is the one given the new loan.
      obtain ⟨hx1, hx2⟩ := List.mem_filter.mp hx
      simp only [Bool.and_eq_true, bne_iff_ne, ne_eq] at hx2
      rw [hpath x1 (fun e => hx2.1 (by cases e; rfl))] at hp
      rw [hpath x2 (fun e => hx2.2 (by cases e; rfl))] at hq
      exact r.apart _ hx1 p q hp hq
    · -- A pair made: the place the new loan reaches is apart from the loan of the other local.
      unfold Checker.apartFrom at hx
      obtain ⟨l, hl, hx⟩ := List.mem_filterMap.mp hx
      split at hx
      · rename_i e hke
        split at hx
        · rename_i hc
          simp only [Option.some.injEq, Prod.mk.injEq] at hx
          obtain ⟨h1, h2⟩ := hx
          subst h1
          subst h2
          simp only [Bool.and_eq_true, bne_iff_ne, ne_eq, List.all_eq_true] at hc
          obtain ⟨hne, hall⟩ := hc
          have hpd : pathOf s' d = some t.path := by
            rw [pathOf_holder s' noTemps, hk, ifPos rfl]; rfl
          simp only at hp hq
          rw [hpd] at hp
          cases hp
          rw [hpath e (fun h => hne (by cases h; rfl)), pathOf_holder s noTemps] at hq
          obtain ⟨Le, hLe, rfl⟩ := Option.map_eq_some_iff.mp hq
          obtain ⟨⟨ew, hew, hewp, hewt, hewr⟩, _, _⟩ := r.loans l hl Le (hke ▸ hLe)
          obtain ⟨⟨tw, htw, htwp, htwt, htwr⟩, _⟩ := ht
          have hwa := hall tw htw ew hew
          unfold Checker.waysApart at hwa
          simp only [Bool.or_eq_true, Bool.not_eq_true'] at hwa
          rcases hwa with hwa | hwa
          · cases e : t.path.overlaps Le.path
            · rfl
            · have := APath.overlaps_of_has htwp hewp e
              rw [this] at hwa
              cases hwa
          · have hl := Way.anchors_anchored r ⟨hewp, hewt, hewr⟩ (k := some (.holder e)) (fun e' he => by
              cases he
              rw [pathOf_holder s noTemps, hLe]; rfl)
            have ht := Way.anchors_anchored r ⟨htwp, htwt, htwr⟩ (k := none) (fun _ he => by cases he)
            have := surelyApart_sound r hl ht hwa
            rw [Path.overlaps_comm]
            simpa [Target.asLoan] using this
        · cases hx
      · cases hx

/-! ## The end of a local's scope -/

theorem endLocal_sim {f : Func} {x : Int} {s : State} {a a' : AState} {u : Unit}
    (r : Rel noTemps s a) (h : (Checker.endLocal f x).run a = .ok (u, a')) :
    ∃ s', (endLocal f x).run s = .ok ((), s') ∧ Rel noTemps s' a' ∧ s'.block = s.block := by
  unfold Checker.endLocal at h
  unfold endLocal
  simp only [AM.run_bind] at h
  split at h
  · rename_i l a1 h1
    obtain ⟨rfl, hm⟩ := localAt_sim h1
    simp only [M.run_bind, hm]
    by_cases hb : borrows l = true
    · simp only [hb, ite_true, AM.run_modify, Except.ok.injEq, Prod.mk.injEq] at h
      obtain ⟨-, rfl⟩ := h
      simp only [hb, ite_true, M.run_modify]
      refine ⟨_, rfl, (Rel.letGo' (d := x.toNat) r ?_ ?_ ?_ ?_ ?_).1, rfl⟩
      · rfl
      · exact Nat.le_refl _
      · exact r.empty
      · rfl
      · intro y hy
        exact (List.mem_filter.mp hy).1
    · simp only [hb, Bool.false_eq_true, ite_false, AM.run_modify, Except.ok.injEq,
        Prod.mk.injEq] at h
      obtain ⟨-, rfl⟩ := h
      simp only [hb, Bool.false_eq_true, ite_false, M.run_modify]
      refine ⟨_, rfl, Rel.restale r _ _ ?_ ?_ ?_ rfl rfl rfl ?_, rfl⟩
      · intro L; split <;> simp
      · intro A; split <;> simp
      · intro A _ L _ has e
        by_cases hLs : L.stale = true
        · have := has.2.1 hLs
          split <;> simp_all
        · have hroot : (L.path.root == x.toNat) = true := by
            revert e; split
            · intro _; assumption
            · intro e; exact absurd e hLs
          obtain ⟨⟨w, hw, hwp, _⟩, _, _⟩ := has
          have : (A.ways.any fun w => w.path.path.root == x.toNat) = true := by
            refine List.any_eq_true.mpr ⟨w, hw, ?_⟩
            rw [← APath.has_root hwp]; exact hroot
          simp [this]
      · intro e he
        simp only [List.mem_cons, List.mem_filter] at he ⊢
        rcases he with he | he
        · left; exact he
        · right; exact ⟨r.empty e he.1, he.2⟩
  · cases h

theorem endLocals_sim {f : Func} : ∀ (xs : List Int) {s : State} {a a' : AState} {u : PUnit},
    Rel noTemps s a → (xs.forM (Checker.endLocal f)).run a = .ok (u, a') →
    ∃ s', (xs.forM (endLocal f)).run s = .ok ((), s') ∧ Rel noTemps s' a' ∧ s'.block = s.block
  | [], s, a, a', u, r, h => by
    have h' : (pure PUnit.unit : AM PUnit).run a = .ok (u, a') := h
    simp only [AM.run_pure, Except.ok.injEq, Prod.mk.injEq] at h'
    obtain ⟨-, rfl⟩ := h'
    exact ⟨s, rfl, r, rfl⟩
  | x :: xs, s, a, a', u, r, h => by
    have h' : (Checker.endLocal f x >>= fun _ => xs.forM (Checker.endLocal f)).run a = .ok (u, a') := h
    rw [AM.run_bind] at h'
    split at h'
    · rename_i v a1 h1
      obtain ⟨s1, hm1, r1, b1⟩ := endLocal_sim r h1
      obtain ⟨s2, hm2, r2, b2⟩ := endLocals_sim xs r1 h'
      refine ⟨s2, ?_, r2, b2.trans b1⟩
      show (endLocal f x >>= fun _ => xs.forM (endLocal f)).run s = _
      rw [M.run_bind, hm1]
      exact hm2
    · cases h'

/-! ## What an rvalue makes -/

/-- What the machine's rvalue made, and what the checker's made, stand for each other. -/
inductive MadeRel (kid : Key → Option Nat) (hp : Nat → Option Path) : Made → AMade → Prop
  | value : MadeRel kid hp .value .value
  | borrow {t : Target} {T : ATarget} {hold : Bool} : TRel kid hp t T →
      MadeRel kid hp (.borrow t hold) (.borrow T hold)
  | stands {t : Target} {T : ATarget} : TRel kid hp t T → MadeRel kid hp (.stands t) (.stands T)
  | changed : MadeRel kid hp .changed .changed

theorem rvalue_Sim {ρ : Temps} {c : Ctx} {s : State} {a : AState} {st : Stmt} (r : Rel ρ s a) :
    Sim ρ s a (rvalue c.prog c.f st) (Checker.rvalue c st) (MadeRel (kidOf s ρ) (pathOf s)) := by
  have K0 : Kept ρ s s a := Kept.refl r
  unfold Checker.rvalue rvalue
  cases hrv : st.rv <;> simp only [hrv]
  case use =>
    refine Sim.cond (fun _ => ?_) (fun _ => ?_)
    · refine Sim.bind (resolve_Sim K0) fun t T s1 a1 k1 ht => ?_
      refine Sim.bind (read_Sim k1.rel ht) fun _ _ s2 a2 k2 _ => ?_
      exact Sim.ret k2.rel (.borrow ht)
    · refine Sim.bind (use_Sim r) fun _ _ s1 a1 k1 _ => ?_
      exact Sim.ret k1.rel .value
  case convert =>
    refine Sim.cond (fun _ => ?_) (fun _ => ?_)
    · refine Sim.bind (resolve_Sim K0) fun t T s1 a1 k1 ht => ?_
      refine Sim.bind (read_Sim k1.rel ht) fun _ _ s2 a2 k2 _ => ?_
      exact Sim.ret k2.rel (.borrow ht)
    · refine Sim.bind (use_Sim r) fun _ _ s1 a1 k1 _ => ?_
      exact Sim.ret k1.rel .value
  case unary =>
    refine Sim.bind (use_Sim r) fun _ _ s1 a1 k1 _ => ?_
    refine Sim.bind (use_Sim k1.rel) fun _ _ s2 a2 k2 _ => ?_
    exact Sim.ret k2.rel .value
  case binary =>
    refine Sim.bind (use_Sim r) fun _ _ s1 a1 k1 _ => ?_
    refine Sim.bind (use_Sim k1.rel) fun _ _ s2 a2 k2 _ => ?_
    exact Sim.ret k2.rel .value
  case len =>
    refine Sim.bind (use_Sim r) fun _ _ s1 a1 k1 _ => ?_
    refine Sim.bind (use_Sim k1.rel) fun _ _ s2 a2 k2 _ => ?_
    exact Sim.ret k2.rel .value
  case cap =>
    refine Sim.bind (use_Sim r) fun _ _ s1 a1 k1 _ => ?_
    refine Sim.bind (use_Sim k1.rel) fun _ _ s2 a2 k2 _ => ?_
    exact Sim.ret k2.rel .value
  case decode =>
    refine Sim.bind (use_Sim r) fun _ _ s1 a1 k1 _ => ?_
    refine Sim.bind (use_Sim k1.rel) fun _ _ s2 a2 k2 _ => ?_
    exact Sim.ret k2.rel .value
  case member =>
    refine Sim.bind (use_Sim r) fun _ _ s1 a1 k1 _ => ?_
    refine Sim.bind (use_Sim k1.rel) fun _ _ s2 a2 k2 _ => ?_
    exact Sim.ret k2.rel .value
  case makeSlice =>
    refine Sim.bind (use_Sim r) fun _ _ s1 a1 k1 _ => ?_
    refine Sim.bind (use_Sim k1.rel) fun _ _ s2 a2 k2 _ => ?_
    exact Sim.ret k2.rel .value
  case makeMap => exact Sim.ret r .value
  case window =>
    refine Sim.bind (use_Sim r) fun _ _ s1 a1 k1 _ => ?_
    refine Sim.bind (use_Sim k1.rel) fun _ _ s2 a2 k2 _ => ?_
    have K2 := k1.trans k2
    refine Sim.bind (resolve_Sim K2) fun t T s3 a3 k3 ht => ?_
    have K3 := K2.trans k3
    refine Sim.cond (fun _ => ?_) (fun _ => ?_)
    · refine Sim.bind (change_Sim K3 ht) fun _ _ s4 a4 k4 _ => ?_
      exact Sim.ret k4.rel .changed
    · refine Sim.bind (read_Sim K3.rel ht) fun _ _ s4 a4 k4 _ => ?_
      exact Sim.cond (fun _ => Sim.ret k4.rel .value) (fun _ => Sim.ret k4.rel (.borrow ht))
  case grow =>
    refine Sim.bind (use_Sim r) fun _ _ s1 a1 k1 _ => ?_
    refine Sim.bind (use_Sim k1.rel) fun _ _ s2 a2 k2 _ => ?_
    have K2 := k1.trans k2
    refine Sim.bind (resolve_Sim K2) fun t T s3 a3 k3 ht => ?_
    refine Sim.bind (change_Sim (K2.trans k3) ht) fun _ _ s4 a4 k4 _ => ?_
    exact Sim.ret k4.rel .changed
  case append =>
    refine Sim.cond (fun _ => Sim.fails_bind) (fun _ => ?_)
    refine Sim.bind (use_Sim r) fun _ _ s1 a1 k1 _ => ?_
    refine Sim.bind (use_Sim k1.rel) fun _ _ s2 a2 k2 _ => ?_
    have K2 := k1.trans k2
    refine Sim.bind (resolve_Sim K2) fun t T s3 a3 k3 ht => ?_
    refine Sim.bind (change_Sim (K2.trans k3) ht) fun _ _ s4 a4 k4 _ => ?_
    exact Sim.ret k4.rel .changed
  case copy =>
    refine Sim.cond (fun _ => Sim.fails_bind) (fun _ => ?_)
    refine Sim.bind (useSource_Sim r) fun _ _ s1 a1 k1 _ => ?_
    refine Sim.bind (resolve_Sim k1) fun t T s2 a2 k2 ht => ?_
    have K2 := k1.trans k2
    refine Sim.bind (mustHold_Sim K2.rel ht) fun _ _ s3 a3 k3 _ => ?_
    refine Sim.bind (write_Sim (K2.trans k3) (ht.elem c.limit)) fun _ _ s4 a4 k4 _ => ?_
    exact Sim.ret k4.rel .value
  case mapEntry =>
    refine Sim.bind (give_Sim r) fun _ _ s1 a1 k1 _ => ?_
    refine Sim.bind (resolve_Sim k1) fun t T s2 a2 k2 ht => ?_
    refine Sim.bind (change_Sim (k1.trans k2) (ht.elem c.limit)) fun _ _ s3 a3 k3 _ => ?_
    exact Sim.ret k3.rel (.stands (ht.elem c.limit))
  case mapEnd =>
    refine Sim.bind (resolve_Sim K0) fun t T s1 a1 k1 ht => ?_
    refine Sim.bind (mustHold_Sim k1.rel ht) fun _ _ s2 a2 k2 _ => ?_
    exact Sim.ret k2.rel .value
  case mapNext =>
    refine Sim.bind (resolve_Sim K0) fun t T s1 a1 k1 ht => ?_
    refine Sim.bind (mustHold_Sim k1.rel ht) fun _ _ s2 a2 k2 _ => ?_
    refine Sim.bind (use_Sim k2.rel) fun _ _ s3 a3 k3 _ => ?_
    refine Sim.bind (use_Sim k3.rel) fun _ _ s4 a4 k4 _ => ?_
    exact Sim.ret k4.rel .value
  case mapKey =>
    refine Sim.bind (use_Sim r) fun _ _ s1 a1 k1 _ => ?_
    refine Sim.bind (resolve_Sim k1) fun t T s2 a2 k2 ht => ?_
    refine Sim.cond_right (fun _ => ?_) (fun _ => ?_)
    · refine Sim.bind (read_Sim k2.rel ht) fun _ _ s3 a3 k3 _ => ?_
      exact Sim.cond (fun _ => Sim.ret k3.rel (.stands (ht.elem c.limit)))
        (fun _ => Sim.cond (fun _ => Sim.fails) (fun _ => Sim.ret k3.rel .value))
    · refine Sim.bind (mustHold_Sim k2.rel ht) fun _ _ s3 a3 k3 _ => ?_
      exact Sim.cond (fun _ => Sim.ret k3.rel (.stands (ht.elem c.limit)))
        (fun _ => Sim.cond (fun _ => Sim.fails) (fun _ => Sim.ret k3.rel .value))
  case mapValue =>
    refine Sim.bind (use_Sim r) fun _ _ s1 a1 k1 _ => ?_
    refine Sim.bind (resolve_Sim k1) fun t T s2 a2 k2 ht => ?_
    refine Sim.cond_right (fun _ => ?_) (fun _ => ?_)
    · refine Sim.bind (read_Sim k2.rel ht) fun _ _ s3 a3 k3 _ => ?_
      exact Sim.cond (fun _ => Sim.ret k3.rel (.stands (ht.elem c.limit)))
        (fun _ => Sim.cond (fun _ => Sim.fails) (fun _ => Sim.ret k3.rel .value))
    · refine Sim.bind (mustHold_Sim k2.rel ht) fun _ _ s3 a3 k3 _ => ?_
      exact Sim.cond (fun _ => Sim.ret k3.rel (.stands (ht.elem c.limit)))
        (fun _ => Sim.cond (fun _ => Sim.fails) (fun _ => Sim.ret k3.rel .value))
  case mapLookup =>
    refine Sim.bind (use_Sim r) fun _ _ s1 a1 k1 _ => ?_
    refine Sim.bind (resolve_Sim k1) fun t T s2 a2 k2 ht => ?_
    refine Sim.bind (read_Sim k2.rel ht) fun _ _ s3 a3 k3 _ => ?_
    exact Sim.cond (fun _ => Sim.fails_bind) (fun _ => Sim.ret k3.rel .value)
  case mapTake =>
    refine Sim.bind (use_Sim r) fun _ _ s1 a1 k1 _ => ?_
    refine Sim.bind (resolve_Sim k1) fun t T s2 a2 k2 ht => ?_
    refine Sim.bind (change_Sim (k1.trans k2) (ht.elem c.limit)) fun _ _ s3 a3 k3 _ => ?_
    exact Sim.ret k3.rel .value
  case pop =>
    refine Sim.bind (resolve_Sim K0) fun t T s1 a1 k1 ht => ?_
    refine Sim.bind (change_Sim k1 ht) fun _ _ s2 a2 k2 _ => ?_
    exact Sim.ret k2.rel .value
  case build =>
    split
    · rename_i heq
      simp only [heq]
      refine Sim.bind (Sim.forM_array _ (fun x _ s a r => give_Sim r) r) fun _ _ s1 a1 k1 _ => ?_
      exact Sim.ret k1.rel .value
    · rename_i o heq
      simp only [heq]
      refine Sim.bind (Sim.forM_array _ (fun x _ s a r => Sim.cond (fun _ => Sim.ret r trivial)
        (fun _ => give_Sim r)) r) fun _ _ s1 a1 k1 _ => ?_
      refine Sim.bind (resolve_Sim k1) fun t T s2 a2 k2 ht => ?_
      refine Sim.bind (read_Sim k2.rel ht) fun _ _ s3 a3 k3 _ => ?_
      exact Sim.ret k3.rel (.borrow ht)
    · rename_i _ h1 h2
      split
      · rename_i heq; exact absurd heq h1
      · rename_i o heq; exact absurd heq (h2 o)
      · exact Sim.fails
  case tag =>
    refine Sim.bind (resolve_Sim K0) fun t T s1 a1 k1 ht => ?_
    refine Sim.bind (read_Sim k1.rel ht) fun _ _ s2 a2 k2 _ => ?_
    exact Sim.ret k2.rel .value
  case new =>
    refine Sim.bind (give_Sim r) fun _ _ s1 a1 k1 _ => ?_
    exact Sim.ret k1.rel .value
  case replace =>
    refine Sim.bind (give_Sim r) fun _ _ s1 a1 k1 _ => ?_
    refine Sim.bind (resolve_Sim k1) fun t T s2 a2 k2 ht => ?_
    refine Sim.bind (change_Sim (k1.trans k2) ht) fun _ _ s3 a3 k3 _ => ?_
    exact Sim.ret k3.rel .value
  case clone =>
    refine Sim.bind (use_Sim r) fun _ _ s1 a1 k1 _ => ?_
    exact Sim.ret k1.rel .value
  all_goals exact Sim.fails

/-! ## Where an assignment puts its value -/

theorem TRel.root (kid : Key → Option Nat) (hp : Nat → Option Path) (d : Nat) :
    TRel kid hp { path := { root := d, steps := [] }, via := none }
      { ways := [{ path := { path := { root := d, steps := [] }, exact := true }, through := [] }],
        via := none } :=
  ⟨⟨_, List.mem_singleton_self _, APath.has_of_exact rfl, by simp, by simp⟩, rfl⟩

theorem MadeRel.kept {ρ : Temps} {s s' : State} {a' : AState} {m : Made} {M : AMade}
    (k : Kept ρ s s' a') (h : MadeRel (kidOf s ρ) (pathOf s) m M) : MadeRel (kidOf s' ρ) (pathOf s') m M := by
  rw [kidOf_eq k.skel, pathOf_eq k.skel]; exact h

theorem store_sim {c : Ctx} {dest : Place} {sp : Option Span} {s : State} {a a' : AState} {m : Made}
    {M : AMade} {u : Unit} (r : Rel noTemps s a) (hM : MadeRel (kidOf s noTemps) (pathOf s) m M)
    (h : (Checker.store c dest sp M).run a = .ok (u, a')) :
    ∃ s', (store c.prog c.f dest m).run s = .ok ((), s') ∧ Rel noTemps s' a' ∧ s'.block = s.block := by
  cases hM
  case changed =>
    simp only [Checker.store, AM.run_pure, Except.ok.injEq, Prod.mk.injEq] at h
    obtain ⟨-, rfl⟩ := h
    exact ⟨s, rfl, r, rfl⟩
  all_goals
    unfold Checker.store at h
    unfold store
    by_cases hg : dest.global = true
    · simp only [hg, ite_true, AM.run_bind, AM.run_throw] at h
      cases h
    simp only [hg, Bool.false_eq_true, ite_false, AM.run_bind] at h
    simp only [hg, Bool.false_eq_true, ite_false, M.run_bind]
    split at h
    · rename_i l a1 h1
      obtain ⟨rfl, hm1⟩ := localAt_sim h1
      simp only [hm1]
      first
        | (by_cases hc : (dest.proj.isEmpty && l.ref) = true
           · simp only [hc, ite_true] at h ⊢
             exact bind_sim r ‹_› h
           · simp only [hc, Bool.false_eq_true, ite_false, AM.run_throw] at h
             cases h)
        | (by_cases hc : (dest.proj.isEmpty && l.dependent && !l.ref) = true
           · simp only [hc, ite_true] at h ⊢
             first
               | exact bind_sim r ‹_› h
               | exact bind_sim r (TRel.root _ _ _) h
           · simp only [hc, Bool.false_eq_true, ite_false, AM.run_throw, AM.run_bind] at h ⊢
             first
               | cases h
               | (split at h
                  · rename_i T a2 h2
                    obtain ⟨rfl, t, hm2, ht⟩ := resolve_sim r h2
                    obtain ⟨s', hm3, k⟩ := write_sim r ht h
                    exact ⟨s', by rw [M.run_bind, hm2]; exact hm3, k.rel, k.block⟩
                  · cases h))
    · cases h

/-! ## Statements -/

/-- A rule both have, where the checker's catches more than the machine's. -/
theorem Sim.cond_imp {α β : Type} {ρ : Temps} {s : State} {a : AState} {cm ca : Prop}
    [Decidable cm] [Decidable ca] {m1 m2 : M α} {am1 am2 : AM β} {R : α → β → Prop}
    (himp : cm → ca) (h2 : ¬ca → Sim ρ s a m2 am2 R)
    (fails : ∀ y a', am1.run a ≠ .ok (y, a')) :
    Sim ρ s a (if cm then m1 else m2) (if ca then am1 else am2) R := by
  by_cases hca : ca
  · intro y a' h
    rw [ifPos hca] at h
    exact absurd h (fails y a')
  · rw [ifNeg hca, ifNeg (fun e => hca (himp e))]
    exact h2 hca

theorem swap_overlap {kid : Key → Option Nat} {hp : Nat → Option Path} {t u : Target} {T U : ATarget}
    (ht : TRel kid hp t T) (hu : TRel kid hp u U)
    (h : (t.path.overlaps u.path && t.path.steps.length != u.path.steps.length) = true) :
    (T.paths.any fun p => U.paths.any fun q =>
      p.path.overlaps q.path && (!p.exact || !q.exact || p.path.steps.length != q.path.steps.length)) = true := by
  obtain ⟨⟨tw, htw, htwp, _⟩, _⟩ := ht
  obtain ⟨⟨uw, huw, huwp, _⟩, _⟩ := hu
  simp only [Target.asLoan] at htwp huwp
  simp only [Bool.and_eq_true, bne_iff_ne, ne_eq] at h
  refine List.any_eq_true.mpr ⟨tw.path, List.mem_map.mpr ⟨tw, htw, rfl⟩,
    List.any_eq_true.mpr ⟨uw.path, List.mem_map.mpr ⟨uw, huw, rfl⟩, ?_⟩⟩
  simp only [Bool.and_eq_true, Bool.or_eq_true, Bool.not_eq_true', bne_iff_ne, ne_eq]
  refine ⟨APath.overlaps_of_has htwp huwp h.1, ?_⟩
  cases e1 : tw.path.exact
  · left; left; rfl
  · cases e2 : uw.path.exact
    · left; right; rfl
    · right
      rw [← APath.has_exact htwp e1, ← APath.has_exact huwp e2]
      exact h.2

theorem Sim.apply_kept {s : State} {a a' : AState} {m : M Unit} {am : AM Unit} {y : Unit}
    {R : Unit → Unit → Prop} (hs : Sim noTemps s a m am R) (h : am.run a = .ok (y, a')) :
    ∃ s', m.run s = .ok ((), s') ∧ Rel noTemps s' a' ∧ s'.block = s.block := by
  obtain ⟨_, s', hm, k, _⟩ := hs y a' h
  exact ⟨s', hm, k.rel, k.block⟩

theorem statement_sim {c : Ctx} {st : Stmt} {s : State} {a a' : AState} {u : Unit}
    (r : Rel noTemps s a) (h : (Checker.statement c st).run a = .ok (u, a')) :
    ∃ s', (statement c.prog c.f st).run s = .ok ((), s') ∧ Rel noTemps s' a' ∧ s'.block = s.block := by
  have K0 : Kept noTemps s s a := Kept.refl r
  unfold Checker.statement at h
  unfold statement
  cases hk : st.kind <;> simp only [hk] at h ⊢
  case assign =>
    rw [AM.run_bind] at h
    split at h
    · rename_i Mv a1 h1
      obtain ⟨m, s1, hm1, k1, hM⟩ := rvalue_Sim (c := c) (st := st) r Mv a1 h1
      obtain ⟨s2, hm2, r2, b2⟩ := store_sim k1.rel (MadeRel.kept k1 hM) h
      exact ⟨s2, by rw [M.run_bind, hm1]; exact hm2, r2, b2.trans k1.block⟩
    · cases h
  case print =>
    obtain ⟨_, s', hm, k, _⟩ := Sim.forM_array st.args (fun x _ s a r => use_Sim (c := c) r) r u a' h
    exact ⟨s', hm, k.rel, k.block⟩
  case delete =>
    have hs : Sim noTemps s a _ _ (fun _ _ => True) :=
      Sim.bind (use_Sim (c := c) (o := st.a) r) fun _ _ s1 a1 k1 _ =>
        Sim.bind (resolve_Sim (c := c) (p := st.base) k1) fun t T s2 a2 k2 ht =>
          change_Sim (c := c) (k1.trans k2) (ht.elem c.limit)
    obtain ⟨_, s', hm, k, _⟩ := hs u a' h
    exact ⟨s', hm, k.rel, k.block⟩
  case clear =>
    have hs : Sim noTemps s a _ _ (fun _ _ => True) :=
      Sim.bind (resolve_Sim (c := c) (p := st.base) K0) fun t T s2 a2 k2 ht =>
        change_Sim (c := c) k2 (ht.elem c.limit)
    obtain ⟨_, s', hm, k, _⟩ := hs u a' h
    exact ⟨s', hm, k.rel, k.block⟩
  case borrow =>
    rw [AM.run_bind] at h
    split at h
    · rename_i T a1 h1
      obtain ⟨rfl, t, hm1, ht⟩ := resolve_sim r h1
      rw [AM.run_bind] at h
      split at h
      · rename_i v a2 h2
        obtain ⟨hm2, r2⟩ := read_sim r ht h2
        simp only [AM.run_ite] at h
        split at h
        · simp only [AM.run_bind, AM.run_throw] at h
          cases h
        rename_i c3
        rw [AM.run_bind] at h
        split at h
        · rename_i l a3 h3
          obtain ⟨rfl, hm3⟩ := localAt_sim h3
          simp only [AM.run_ite] at h
          split at h
          · simp only [AM.run_bind, AM.run_throw] at h
            cases h
          rename_i c4
          obtain ⟨s', hm4, r4, b4⟩ := bind_sim r2 ht h
          refine ⟨s', ?_, r4, b4⟩
          simp only [M.run_bind, hm1, hm2, M.run_ite, c3, c4, ite_false, hm3, hm4, Bool.false_eq_true]
        · cases h
      · cases h
    · cases h
  case «end» =>
    rw [Array.forM_eq_list] at h ⊢
    exact endLocals_sim st.locals.toList r h
  case drop => cases h
  case held => cases h
  case swap =>
    refine Sim.apply_kept (R := fun _ _ => True) ?_ h
    refine Sim.bind (resolve_Sim K0) fun t T s1 a1 k1 ht => ?_
    refine Sim.bind (resolve_Sim k1) fun t' T' s2 a2 k2 ht' => ?_
    refine Sim.cond_imp (swap_overlap ht ht') (fun _ => ?_) ?_
    · refine Sim.cond_right (fun _ => Sim.fails_bind) (fun _ => ?_)
      refine Sim.bind (change_Sim (c := c) (k1.trans k2) ht) fun _ _ s3 a3 k3 _ => ?_
      exact change_Sim (c := c) ((k1.trans k2).trans k3) ht'
    · intro y a'' e
      simp only [AM.run_bind, AM.run_throw] at e
      cases e

end CbModel.Proof
