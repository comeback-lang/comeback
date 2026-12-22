import CbModel.Proof.Relation

/-!
# Places: the checker's rules on places follow the machine

For each action on places, where the checker's action passes from a summary that stands for
a state of the machine, the machine's action passes from that state too, and the summary the
checker ends with stands for the state the machine ends in.
-/

namespace CbModel.Proof

open CbModel CbModel.Mir
open CbModel.Checker (Key APath Way ALoan AState Ctx AM ATarget Rule)

set_option linter.unusedSimpArgs false

/-! ## What an action keeps -/

/-- The machine went from `s` to `s'`, `a'` stands for `s'`, and the ids and holders of the
loans, the next id and the block are as they were. -/
structure Kept (ρ : Temps) (s s' : State) (a' : AState) : Prop where
  rel : Rel ρ s' a'
  skel : skel s' = skel s
  next : s'.nextLoan = s.nextLoan
  block : s'.block = s.block

theorem Kept.refl {ρ : Temps} {s : State} {a : AState} (r : Rel ρ s a) : Kept ρ s s a :=
  ⟨r, rfl, rfl, rfl⟩

theorem Kept.trans {ρ : Temps} {s s1 s2 : State} {a1 a2 : AState} (k1 : Kept ρ s s1 a1)
    (k2 : Kept ρ s1 s2 a2) : Kept ρ s s2 a2 :=
  ⟨k2.rel, k2.skel.trans k1.skel, k2.next.trans k1.next, k2.block.trans k1.block⟩

theorem kidOf_eq {s s' : State} {ρ : Temps} (h : skel s' = skel s) : kidOf s' ρ = kidOf s ρ := by
  simp only [kidOf, h]

theorem pathOf_eq {s s' : State} (h : skel s' = skel s) : pathOf s' = pathOf s := by
  simp only [pathOf, h]

theorem keyLoan_holder (s : State) (ρ : Temps) (d : Nat) :
    keyLoan s ρ (.holder d) = s.loans.find? (·.holder == some d) := rfl

/-! ## Loans changed one by one -/

theorem keyLoan_map {s s' : State} {ρ : Temps} (g : Loan → Loan)
    (hg : ∀ L, (g L).id = L.id ∧ (g L).holder = L.holder) (hl : s'.loans = s.loans.map g)
    (k : Key) : keyLoan s' ρ k = (keyLoan s ρ k).map g := by
  cases k with
  | holder d =>
    simp only [keyLoan, hl, List.find?_map]
    congr 2
    funext L
    simp [Function.comp, (hg L).2]
  | temp i =>
    simp only [keyLoan]
    split
    · simp only [hl, List.find?_map]
      congr 2
      funext L
      simp [Function.comp, (hg L).1]
    · rfl

theorem skel_map {s s' : State} (g : Loan → Loan)
    (hg : ∀ L, (g L).id = L.id ∧ (g L).holder = L.holder ∧ (g L).path = L.path)
    (hl : s'.loans = s.loans.map g) :
    skel s' = skel s := by
  simp only [skel, hl, List.map_map]
  congr 1
  funext L
  simp [Function.comp, (hg L).1, (hg L).2.1, (hg L).2.2]

/-- Stale flags raised on both sides, and new places that hold no value, keep the relation,
if every loan the machine makes stale has an entry the checker makes stale. -/
theorem Rel.restale {ρ : Temps} {s s' : State} {a a' : AState} (r : Rel ρ s a)
    (g : Loan → Loan) (G : ALoan → ALoan)
    (hg : ∀ L, (g L).id = L.id ∧ (g L).holder = L.holder ∧ (g L).path = L.path ∧
      (g L).through = L.through ∧ (g L).hold = L.hold)
    (hG : ∀ A, (G A).key = A.key ∧ (G A).ways = A.ways ∧ (G A).hold = A.hold ∧
      (G A).absent = A.absent)
    (hs : ∀ A ∈ a.loans, ∀ L, keyLoan s ρ A.key = some L → A.has (kidOf s ρ) (pathOf s) L →
      (g L).stale = true → (G A).stale = true)
    (hl : s'.loans = s.loans.map g) (hn : s'.nextLoan = s.nextLoan)
    (hl' : a'.loans = a.loans.map G) (he : ∀ e ∈ s'.empty, e ∈ a'.empty)
    (ha : ∀ x ∈ a'.apart, x ∈ a.apart := by intro _ h; exact h) : Rel ρ s' a' := by
  have hg2 : ∀ L, (g L).id = L.id ∧ (g L).holder = L.holder := fun L => ⟨(hg L).1, (hg L).2.1⟩
  have hk := keyLoan_map (ρ := ρ) g hg2 hl
  have hsk := skel_map g (fun L => ⟨(hg L).1, (hg L).2.1, (hg L).2.2.1⟩) hl
  refine ⟨he, ?_, ?_, ?_, ?_, ?_⟩
  · intro A' hA' L' hL'
    rw [hl'] at hA'
    obtain ⟨A, hA, rfl⟩ := List.mem_map.mp hA'
    rw [hk, (hG A).1] at hL'
    obtain ⟨L, hL, rfl⟩ := Option.map_eq_some_iff.mp hL'
    have has := r.loans A hA L hL
    rw [kidOf_eq hsk, pathOf_eq hsk]
    obtain ⟨⟨w, hw, hwp, hwt, hwr⟩, h2, h3⟩ := has
    refine ⟨⟨w, (hG A).2.1 ▸ hw, ?_, ?_, ?_⟩, fun e => hs A hA L hL ⟨⟨w, hw, hwp, hwt, hwr⟩, h2, h3⟩ e, ?_⟩
    · rw [(hg L).2.2.1]; exact hwp
    · rw [(hg L).2.2.2.1]; exact hwt
    · rw [(hg L).2.2.1]; exact hwr
    · intro e; rw [(hg L).2.2.2.2]; exact h3 ((hG A).2.2.1 ▸ e)
  · intro A' hA' hab
    rw [hl'] at hA'
    obtain ⟨A, hA, rfl⟩ := List.mem_map.mp hA'
    obtain ⟨L, hL⟩ := r.present A hA ((hG A).2.2.2 ▸ hab)
    exact ⟨g L, by rw [hk, (hG A).1, hL]; rfl⟩
  · intro k L' hL'
    rw [hk] at hL'
    obtain ⟨L, hL, _⟩ := Option.map_eq_some_iff.mp hL'
    obtain ⟨A, hA, hAk⟩ := r.entry k L hL
    exact ⟨G A, hl' ▸ List.mem_map_of_mem hA, (hG A).1.trans hAk⟩
  · intro L' hL'
    rw [hl] at hL'
    obtain ⟨L, hL, rfl⟩ := List.mem_map.mp hL'
    rw [(hg L).1, hn]
    exact r.fresh L hL
  · intro x hx p q hp hq
    rw [pathOf_eq hsk] at hp hq
    exact r.apart x (ha x hx) p q hp hq

/-- Places that hold no value change on both sides alike. -/
theorem Rel.reempty {ρ : Temps} {s s' : State} {a a' : AState} (r : Rel ρ s a)
    (hl : s'.loans = s.loans) (hn : s'.nextLoan = s.nextLoan) (hl' : a'.loans = a.loans)
    (he : ∀ e ∈ s'.empty, e ∈ a'.empty) (ha : ∀ x ∈ a'.apart, x ∈ a.apart := by intro _ h; exact h) :
    Rel ρ s' a' :=
  Rel.restale r id id (fun _ => ⟨rfl, rfl, rfl, rfl, rfl⟩) (fun _ => ⟨rfl, rfl, rfl, rfl⟩)
    (fun A _ L _ has e => has.2.1 e) (by simpa using hl) hn (by simpa using hl') he ha

/-! ## Locals and steps -/

theorem localAt_sim {f : Func} {r : Int} {a a' : AState} {l : Local}
    (h : (Checker.localAt f r).run a = .ok (l, a')) :
    a' = a ∧ ∀ s, (localAt f r).run s = .ok (l, s) := by
  unfold Checker.localAt at h
  unfold localAt
  by_cases hr : r < 0
  · simp [hr] at h
  · cases hl : f.locals[r.toNat]? with
    | none => simp [hr, hl] at h
    | some l' =>
      simp [hr, hl] at h
      obtain ⟨rfl, rfl⟩ := h
      simp [hr, hl]

theorem toStep_sim {p : Proj} {a a' : AState} {st : Step}
    (h : (Checker.toStep p).run a = .ok (st, a')) :
    a' = a ∧ ∀ s, (toStep p).run s = .ok (st, s) := by
  unfold Checker.toStep at h
  unfold toStep
  cases hk : p.kind <;> simp [hk] at h ⊢ <;> (try obtain ⟨rfl, rfl⟩ := h) <;> simp

theorem toSteps_sim : ∀ (xs : List Proj) {a a' : AState} {ys : List Step},
    (xs.mapM Checker.toStep).run a = .ok (ys, a') →
    a' = a ∧ ∀ s, (xs.mapM toStep).run s = .ok (ys, s)
  | [], a, a', ys, h => by
    simp at h
    obtain ⟨rfl, rfl⟩ := h
    simp
  | x :: xs, a, a', ys, h => by
    simp only [List.mapM_cons, AM.run_bind] at h
    split at h
    · rename_i st a1 h1
      obtain ⟨rfl, hm1⟩ := toStep_sim h1
      split at h
      · rename_i zs a2 h2
        obtain ⟨rfl, hm2⟩ := toSteps_sim xs h2
        simp at h
        obtain ⟨rfl, rfl⟩ := h
        refine ⟨rfl, fun s => ?_⟩
        simp only [List.mapM_cons, M.run_bind, hm1, hm2]
        rfl
      · cases h
    · cases h

/-! ## Loans and targets -/

theorem loanOf_sim {ρ : Temps} {s : State} {a a' : AState} {d : Nat} {A : ALoan}
    (r : Rel ρ s a) (h : (Checker.loanOf d).run a = .ok (A, a')) :
    a' = a ∧ A ∈ a.loans ∧ A.key = .holder d ∧ ∃ L, (loanOf d).run s = .ok (L, s) ∧
      keyLoan s ρ (.holder d) = some L ∧ A.has (kidOf s ρ) (pathOf s) L := by
  unfold Checker.loanOf at h
  simp only [AM.run_bind, AM.run_get] at h
  split at h
  · simp at h
  · rename_i A0 hf
    by_cases ha : A0.absent = true
    · simp [ha] at h
    · by_cases hs : A0.stale = true
      · simp [ha, hs] at h
      · simp [ha, hs] at h
        obtain ⟨rfl, rfl⟩ := h
        have hA := List.mem_of_find?_eq_some hf
        have hk : A0.key = .holder d := by simpa using List.find?_some hf
        obtain ⟨L, hL⟩ := r.present A0 hA (by simpa using ha)
        rw [hk] at hL
        have has := r.loans A0 hA L (hk ▸ hL)
        have hLs : L.stale = false := by
          cases e : L.stale
          · rfl
          · exact absurd (has.2.1 e) hs
        refine ⟨rfl, hA, hk, L, ?_, hL, has⟩
        unfold loanOf
        simp only [M.run_bind, M.run_get]
        rw [← keyLoan_holder s ρ d, hL]
        simp [hLs]

theorem resolve_sim {ρ : Temps} {c : Ctx} {s : State} {a a' : AState} {p : Place} {T : ATarget}
    (r : Rel ρ s a) (h : (Checker.resolve c p).run a = .ok (T, a')) :
    a' = a ∧ ∃ t, (resolve c.f p).run s = .ok (t, s) ∧ TRel (kidOf s ρ) (pathOf s) t T := by
  unfold Checker.resolve at h
  unfold resolve
  by_cases hg : p.global = true
  · simp only [hg, ite_true, AM.run_bind, AM.run_throw, AM.run_ite] at h
    cases h
  simp only [hg, Bool.false_eq_true, ite_false, AM.run_bind, AM.run_ite] at h
  simp only [hg, Bool.false_eq_true, ite_false, M.run_bind, M.run_ite]
  split at h
  · rename_i steps a1 h1
    obtain ⟨rfl, hm1⟩ := toSteps_sim _ h1
    rw [hm1 s]
    simp only []
    split at h
    · rename_i l a2 h2
      obtain ⟨rfl, hm2⟩ := localAt_sim h2
      rw [hm2 s]
      simp only []
      by_cases hb : borrows l = true
      · simp only [hb, ite_true, AM.run_bind] at h
        simp only [hb, ite_true, M.run_bind]
        split at h
        · rename_i A a3 h3
          obtain ⟨rfl, hA, hk, L, hm3, hL, has⟩ := loanOf_sim r h3
          rw [hm3]
          simp at h
          obtain ⟨rfl, rfl⟩ := h
          refine ⟨rfl, _, rfl, ?_, by simp⟩
          obtain ⟨⟨w, hw, hwp, hwt, hwr⟩, _, _⟩ := has
          let w' : Way := Way.reach c.f c.limit A.key steps w
          have hw' : w'.has (kidOf s ρ) (pathOf s) (Target.asLoan ⟨⟨L.path.root, L.path.steps ++ steps⟩, some L⟩) := by
            refine ⟨APath.extend_has c.limit steps hwp, ?_, ?_⟩
            · intro k hk' id hid
              simp only [Target.asLoan, Target.spared, List.mem_cons]
              rcases List.mem_cons.mp hk' with rfl | hk'
              · rw [hk, kidOf_of_keyLoan hL] at hid
                left; exact (Option.some.inj hid).symm
              · right; exact hwt k hk' id hid
            · intro d' xs hr
              -- Steps from the loan the place is reached through.
              have own : ∀ xs', some (A.key, steps) = some (Key.holder d', xs') →
                  ∃ p, pathOf s d' = some p ∧
                    (Target.asLoan ⟨⟨L.path.root, L.path.steps ++ steps⟩, some L⟩).path =
                      { root := p.root, steps := p.steps ++ xs' } := by
                intro xs' hr'
                simp only [Option.some.injEq, Prod.mk.injEq] at hr'
                obtain ⟨hkd, rfl⟩ := hr'
                rw [hk] at hkd
                injection hkd with hkd
                subst hkd
                refine ⟨L.path, ?_, rfl⟩
                rw [pathOf_holder s ρ, hL]; rfl
              simp only [w', Checker.Way.reach, Checker.Way.relOn] at hr
              split at hr
              · rename_i e d0 xs0 hk0 hr0
                split at hr
                · -- Steps from the loan the temporary was made from.
                  simp only [Option.some.injEq, Prod.mk.injEq, Key.holder.injEq] at hr
                  obtain ⟨rfl, rfl⟩ := hr
                  obtain ⟨p, hp, hLp⟩ := hwr _ _ hr0
                  refine ⟨p, hp, ?_⟩
                  simp only [Target.asLoan, hLp, List.append_assoc]
                · exact own xs (hk0 ▸ hr)
              · exact own xs hr
          obtain ⟨v, hv, hwv⟩ := normalize_keeps (A.ways.map (Way.reach c.f c.limit A.key steps))
            w' (List.mem_map.mpr ⟨w, hw, rfl⟩)
          exact ⟨v, hv, Way.within_has hwv hw'⟩
        · cases h
      · simp only [hb, Bool.false_eq_true, ite_false] at h
        simp only [hb, Bool.false_eq_true, ite_false]
        simp at h
        obtain ⟨rfl, rfl⟩ := h
        refine ⟨rfl, _, rfl, ⟨_, List.mem_singleton_self _, ?_, ?_⟩, by simp⟩
        · have := APath.extend_has c.limit steps
            (APath.has_of_exact (ap := { path := { root := p.root.toNat, steps := [] }, exact := true }) rfl)
          simpa [Target.asLoan] using this
        · simp
    · cases h
  · cases h

/-! ## Places that must hold a value -/

theorem mustHold_sim {ρ : Temps} {kid : Key → Option Nat} {hp : Nat → Option Path} {s : State} {a a' : AState}
    {t : Target} {T : ATarget} {u : Unit}
    (r : Rel ρ s a) (ht : TRel kid hp t T) (h : (Checker.mustHold T).run a = .ok (u, a')) :
    a' = a ∧ (mustHold t).run s = .ok ((), s) := by
  unfold Checker.mustHold at h
  simp only [AM.run_bind, AM.run_get, AM.run_ite] at h
  split at h
  · simp at h
  · rename_i hc
    simp at h
    refine ⟨h.symm, ?_⟩
    unfold mustHold
    simp only [M.run_bind, M.run_get, M.run_ite]
    have : (s.empty.any (·.overlaps t.path)) = false := by
      rw [Bool.eq_false_iff]
      intro he
      obtain ⟨e, hes, heo⟩ := List.any_eq_true.mp he
      apply hc
      obtain ⟨⟨w, hw, hwp, _⟩, _⟩ := ht
      exact List.any_eq_true.mpr ⟨e, r.empty e hes, List.any_eq_true.mpr
        ⟨w.path, List.mem_map.mpr ⟨w, hw, rfl⟩, APath.overlaps_of_has_right hwp heo⟩⟩
    simp [this]

/-! ## Reads -/

theorem readStale_rel {ρ : Temps} {c : Ctx} {s : State} {a a' : AState} {T : ATarget} {u : Unit}
    (r : Rel ρ s a) (h : (Checker.readStale c T).run a = .ok (u, a')) : Rel ρ s a' := by
  unfold Checker.readStale at h
  simp only [AM.run_modify, Except.ok.injEq, Prod.mk.injEq] at h
  obtain ⟨-, rfl⟩ := h
  refine Rel.restale r id _ (fun _ => ⟨rfl, rfl, rfl, rfl, rfl⟩) ?_ ?_ (List.map_id _).symm rfl rfl
    (by simpa using r.empty)
  · intro A
    split <;> (try split) <;> simp_all
  · intro A _ L _ has e
    have hA := has.2.1 e
    split <;> (try split) <;> simp_all

theorem read_sim {ρ : Temps} {kid : Key → Option Nat} {hp : Nat → Option Path} {c : Ctx} {s : State} {a a' : AState}
    {t : Target} {T : ATarget} {u : Unit}
    (r : Rel ρ s a) (ht : TRel kid hp t T) (h : (Checker.read c T).run a = .ok (u, a')) :
    (mustHold t).run s = .ok ((), s) ∧ Rel ρ s a' := by
  unfold Checker.read at h
  simp only [AM.run_bind] at h
  split at h
  · rename_i v a1 h1
    obtain ⟨rfl, hm⟩ := mustHold_sim r ht h1
    exact ⟨hm, readStale_rel r h⟩
  · cases h

/-! ## Making loans stale -/

theorem makeStale_sim {ρ : Temps} {s : State} {a a' : AState} {t : Target} {T : ATarget} {u : Unit}
    (r : Rel ρ s a) (ht : TRel (kidOf s ρ) (pathOf s) t T) (h : (Checker.makeStale T).run a = .ok (u, a')) :
    ∃ s', (makeStale t).run s = .ok ((), s') ∧ Kept ρ s s' a' ∧ s'.empty = s.empty ∧
      a'.empty = a.empty := by
  unfold Checker.makeStale at h
  simp only [AM.run_modify, Except.ok.injEq, Prod.mk.injEq] at h
  obtain ⟨-, rfl⟩ := h
  unfold makeStale
  refine ⟨_, rfl, ⟨Rel.restale r _ _ ?_ ?_ ?_ rfl rfl rfl (by simpa using r.empty), ?_, rfl, rfl⟩, rfl, rfl⟩
  · intro L; split <;> simp
  · intro A; split <;> simp
  · intro A hA L hL has e
    by_cases hLs : L.stale = true
    · have := has.2.1 hLs
      split <;> simp_all
    · have hc : (!L.stale && !t.spared.contains L.id && L.path.overlaps t.path &&
          (!L.hold || decide (t.path.steps.length ≤ L.path.steps.length))) = true := by
        revert e; split
        · intro _; assumption
        · intro e; exact absurd e hLs
      simp only [Bool.and_eq_true, Bool.not_eq_true', Bool.or_eq_true, decide_eq_true_eq] at hc
      obtain ⟨⟨⟨_, hsp⟩, hov⟩, hhold⟩ := hc
      obtain ⟨⟨w, hw, hwp, hwt, hwr⟩, _, h3⟩ := has
      obtain ⟨⟨tw, htw, htwp, htwt, htwr⟩, _⟩ := ht
      have may : Checker.mayStale a T A = true := by
        unfold Checker.mayStale
        refine List.any_eq_true.mpr ⟨w, hw, List.any_eq_true.mpr ⟨tw, htw, ?_⟩⟩
        simp only [Bool.and_eq_true, Bool.not_eq_true', Bool.or_eq_true, decide_eq_true_eq]
        refine ⟨?_, Or.inl ⟨⟨?_, APath.overlaps_of_has hwp htwp hov⟩, ?_⟩⟩
        · cases e2 : tw.through.contains A.key
          · rfl
          · have hk := List.contains_iff_mem.mp e2
            have := htwt A.key hk L.id (kidOf_of_keyLoan hL)
            simp only [Target.asLoan] at this
            rw [List.contains_iff_mem.mpr this] at hsp
            cases hsp
        · -- Ways that are surely apart reach places that do not overlap.
          cases ea : Checker.surelyApart a A.key w tw
          · rfl
          · exfalso
            have hl := Way.anchors_anchored r ⟨hwp, hwt, hwr⟩ (k := some A.key) (fun e he => by
              have he' : A.key = .holder e := Option.some.inj he
              rw [he'] at hL
              rw [pathOf_holder s ρ, hL]; rfl)
            have ht := Way.anchors_anchored r ⟨htwp, htwt, htwr⟩ (k := none) (fun e he => by cases he)
            have := surelyApart_sound r hl ht ea
            simp only [Target.asLoan] at this
            rw [this] at hov
            cases hov
        · cases hh : A.hold
          · left; left; rfl
          · cases hx : w.path.exact
            · left; right; rfl
            · right
              have hL1 := h3 hh
              have hlen : t.path.steps.length ≤ L.path.steps.length := by
                rcases hhold with h | h
                · rw [hL1] at h; cases h
                · exact h
              have heq := APath.has_exact hwp hx
              have := APath.has_length htwp
              simp only [Target.asLoan] at this
              rw [← heq]; omega
      simp [may]
  · simp only [skel, List.map_map]
    congr 1; funext L; simp only [Function.comp]; split <;> rfl

/-! ## Writes -/

theorem mayWrite_of_has {prog : Program} {f : Func} {ap : APath} {q : Path} (h : ap.has q)
    (m : mayWrite prog f ap.path = true) : mayWrite prog f q = true := by
  have hr := APath.has_root h
  have hp := APath.has_prefix h
  unfold mayWrite at *
  rw [hr]
  split at m
  · rfl
  · rename_i l hl
    by_cases hq : q.steps.isEmpty = true
    · have : ap.path.steps.isEmpty = true := by
        rw [List.isEmpty_iff] at hq ⊢
        rw [hq] at hp
        exact List.prefix_nil.mp hp
      simp only [hq, this] at m ⊢
      exact m
    · simp only [hq, Bool.false_eq_true, Bool.and_false, ite_false] at ⊢
      split at m <;> simp_all

/-- Where the function may call through a place the checker names, it may call through every
place that stands behind it: what it may write it may write there too (`mayWrite_of_has`), and
a parameter that it was lent to call is asked for by its local alone, which the two places
share. -/
theorem mayCall_of_has {prog : Program} {f : Func} {ap : APath} {q : Path} (h : ap.has q)
    (m : mayCall prog f ap.path = true) : mayCall prog f q = true := by
  unfold mayCall at *
  rw [Bool.or_eq_true] at m ⊢
  rcases m with m | m
  · exact Or.inl (mayWrite_of_has h m)
  · right
    rw [APath.has_root h]
    exact m

theorem write_sim {ρ : Temps} {c : Ctx} {s : State} {a a' : AState} {t : Target} {T : ATarget}
    {u : Unit} (r : Rel ρ s a) (ht : TRel (kidOf s ρ) (pathOf s) t T)
    (h : (Checker.write c T).run a = .ok (u, a')) :
    ∃ s', (write c.prog c.f t).run s = .ok ((), s') ∧ Kept ρ s s' a' := by
  obtain ⟨⟨tw, htw, htwp, htwt⟩, hv⟩ := ht
  simp only [Target.asLoan] at htwp
  unfold Checker.write at h
  simp only [AM.run_bind, AM.run_get, AM.run_ite, AM.run_throw, AM.run_pure] at h
  split at h
  · cases h
  rename_i c1
  split at h
  · cases h
  rename_i c2
  split at h
  · rename_i v a1 h1
    obtain ⟨s1, hm1, k1, he1, he1'⟩ := makeStale_sim r ⟨⟨tw, htw, htwp, htwt⟩, hv⟩ h1
    simp only [AM.run_modify, Except.ok.injEq, Prod.mk.injEq] at h
    obtain ⟨-, rfl⟩ := h
    have m1 : mayWrite c.prog c.f t.path = true := by
      cases hall : T.paths.all (fun ap => mayWrite c.prog c.f ap.path)
      · simp [hall] at c1
      · exact mayWrite_of_has htwp (List.all_eq_true.mp hall _ (List.mem_map.mpr ⟨tw, htw, rfl⟩))
    have m2 : (s.empty.any fun e => e.covers t.path && decide (e.steps.length < t.path.steps.length)) = false := by
      rw [Bool.eq_false_iff]
      intro hc
      obtain ⟨e, hes, hec⟩ := List.any_eq_true.mp hc
      simp only [Bool.and_eq_true, decide_eq_true_eq] at hec
      apply c2
      refine List.any_eq_true.mpr ⟨e, r.empty e hes, List.any_eq_true.mpr ⟨tw.path, List.mem_map.mpr ⟨tw, htw, rfl⟩, ?_⟩⟩
      unfold Checker.mayCoverPart
      split
      · rename_i hx
        have := APath.has_exact htwp hx
        rw [← this]
        simp [hec.1, hec.2]
      · exact APath.overlaps_of_has_right htwp (Path.covers_overlaps hec.1)
    refine ⟨{ s1 with empty := s1.empty.filter fun e => !t.path.covers e }, ?_, ⟨?_, ?_, ?_, ?_⟩⟩
    · unfold write
      simp only [M.run_bind, M.run_get, M.run_ite, m1, m2, Bool.not_true, Bool.false_eq_true, ite_false,
        hm1, M.run_modify]
    · refine Rel.reempty k1.rel rfl rfl rfl ?_
      intro e he
      simp only [List.mem_filter, Bool.not_eq_true'] at he
      simp only [List.mem_filter, Bool.or_eq_true, Bool.not_eq_true']
      refine ⟨he1' ▸ r.empty e (he1 ▸ he.1), Or.inr ?_⟩
      rw [Bool.eq_false_iff]
      intro hall
      have hx := List.all_eq_true.mp hall tw.path (List.mem_map.mpr ⟨tw, htw, rfl⟩)
      simp only [Bool.and_eq_true] at hx
      have := APath.has_exact htwp hx.1
      rw [← this] at hx
      rw [hx.2] at he
      cases he.2
    · exact k1.skel
    · exact k1.next
    · exact k1.block
  · cases h

theorem change_sim {ρ : Temps} {c : Ctx} {s : State} {a a' : AState} {t : Target} {T : ATarget}
    {u : Unit} (r : Rel ρ s a) (ht : TRel (kidOf s ρ) (pathOf s) t T)
    (h : (Checker.change c T).run a = .ok (u, a')) :
    ∃ s', (change c.prog c.f t).run s = .ok ((), s') ∧ Kept ρ s s' a' := by
  unfold Checker.change at h
  simp only [AM.run_bind] at h
  split at h
  · rename_i v a1 h1
    obtain ⟨rfl, hm1⟩ := mustHold_sim r ht h1
    obtain ⟨s', hm2, k⟩ := write_sim r ht h
    refine ⟨s', ?_, k⟩
    unfold change
    simp only [M.run_bind, hm1, hm2]
  · cases h

/-! ## Moves -/

theorem move_sim {ρ : Temps} {c : Ctx} {s : State} {a a' : AState} {p : Place} {u : Unit}
    (r : Rel ρ s a) (h : (Checker.move c p).run a = .ok (u, a')) :
    ∃ s', (move c.prog c.f p).run s = .ok ((), s') ∧ Kept ρ s s' a' := by
  unfold Checker.move at h
  simp only [AM.run_bind, AM.run_ite, AM.run_throw] at h
  split at h
  · rename_i T a1 h1
    obtain ⟨rfl, t, hm1, ht⟩ := resolve_sim r h1
    split at h
    · rename_i v a2 h2
      obtain ⟨rfl, hm2⟩ := mustHold_sim r ht h2
      split at h
      · cases h
      rename_i c3
      split at h
      · cases h
      rename_i c4
      split at h
      · rename_i v3 a3 h3
        obtain ⟨s3, hm3, k3, he3, he3'⟩ := makeStale_sim r ht h3
        obtain ⟨⟨tw, htw, htwp, _⟩, hv⟩ := ht
        simp only [Target.asLoan] at htwp
        have c3' := Bool.eq_false_iff.mpr c3
        simp only [Bool.or_eq_false_iff, List.any_eq_false, Bool.not_eq_true', Bool.or_eq_true,
          not_or] at c3'
        obtain ⟨hvia, hall⟩ := c3'
        split at h
        · rename_i ap hps
          simp only [AM.run_modify, Except.ok.injEq, Prod.mk.injEq] at h
          obtain ⟨-, rfl⟩ := h
          have hmem : tw.path ∈ T.paths := List.mem_map.mpr ⟨tw, htw, rfl⟩
          have hap : tw.path = ap := by rw [hps] at hmem; simpa using hmem
          obtain ⟨hx, hel⟩ := hall tw.path hmem
          have hx' : tw.path.exact = true := by simpa using hx
          have hpath : t.path = ap.path := hap ▸ APath.has_exact htwp hx'
          have hvia' : t.via.isSome = false := by rw [← hv]; exact hvia
          have hel' : t.path.steps.contains Step.elem = false := by
            rw [hpath, ← hap]; simpa using hel
          have c4' : (typesAlong c.prog c.f p).dropLast.any (hasCleanup c.prog.types) = false :=
            Bool.eq_false_iff.mpr c4
          refine ⟨{ s3 with empty := t.path :: s3.empty.filter fun e => !t.path.covers e }, ?_,
            ⟨?_, k3.skel, k3.next, k3.block⟩⟩
          · unfold move
            simp only [M.run_bind, hm1, hm2, M.run_ite, hvia', hel', c4', Bool.or_false,
              Bool.false_eq_true, ite_false, hm3, M.run_modify]
          · refine Rel.reempty k3.rel rfl rfl rfl ?_
            intro e he
            rw [hpath] at he
            simp only [List.mem_cons, List.mem_filter] at he ⊢
            rcases he with he | he
            · left; exact he
            · right; exact ⟨he3' ▸ r.empty e (he3 ▸ he.1), he.2⟩
        · simp at h
      · cases h
    · cases h
  · cases h

/-! ## Operands -/

theorem use_sim {ρ : Temps} {c : Ctx} {s : State} {a a' : AState} {o : Operand} {u : Unit}
    (r : Rel ρ s a) (h : (Checker.use c o).run a = .ok (u, a')) :
    ∃ s', (use c.prog c.f o).run s = .ok ((), s') ∧ Kept ρ s s' a' := by
  unfold Checker.use at h
  unfold use
  cases hk : o.kind <;> simp only [hk] at h ⊢
  case copy =>
    simp only [AM.run_bind] at h
    split at h
    · rename_i T a1 h1
      obtain ⟨rfl, t, hm1, ht⟩ := resolve_sim r h1
      obtain ⟨hm, r'⟩ := read_sim r ht h
      exact ⟨s, by simp only [M.run_bind, hm1, hm], Kept.refl r'⟩
    · cases h
  case move => exact move_sim r h
  all_goals
    simp only [AM.run_pure, Except.ok.injEq, Prod.mk.injEq] at h
    obtain ⟨-, rfl⟩ := h
    exact ⟨s, rfl, Kept.refl r⟩

theorem useSource_sim {ρ : Temps} {c : Ctx} {s : State} {a a' : AState} {o : Operand} {u : Unit}
    (r : Rel ρ s a) (h : (Checker.useSource c o).run a = .ok (u, a')) :
    ∃ s', (use c.prog c.f o).run s = .ok ((), s') ∧ Kept ρ s s' a' := by
  unfold Checker.useSource at h
  unfold use
  cases hk : o.kind <;> simp only [hk] at h ⊢
  case copy =>
    simp only [AM.run_bind] at h
    split at h
    · rename_i T a1 h1
      obtain ⟨rfl, t, hm1, ht⟩ := resolve_sim r h1
      obtain ⟨rfl, hm⟩ := mustHold_sim r ht h
      exact ⟨s, by simp only [M.run_bind, hm1, hm], Kept.refl r⟩
    · cases h
  case move => exact move_sim r h
  all_goals
    simp only [AM.run_pure, Except.ok.injEq, Prod.mk.injEq] at h
    obtain ⟨-, rfl⟩ := h
    exact ⟨s, rfl, Kept.refl r⟩

theorem give_sim {ρ : Temps} {c : Ctx} {s : State} {a a' : AState} {o : Operand} {u : Unit}
    (r : Rel ρ s a) (h : (Checker.give c o).run a = .ok (u, a')) :
    ∃ s', (give c.prog c.f o).run s = .ok ((), s') ∧ Kept ρ s s' a' := by
  unfold Checker.give at h
  unfold give
  by_cases hc : (o.kind == .copy && isMove c.prog.types o.type) = true
  · simp [hc] at h
  · simp only [hc, Bool.false_eq_true, ite_false, AM.run_ite, M.run_ite] at h ⊢
    exact use_sim r h

/-! ## Following the checker step by step -/

/-- Wherever the checker's action passes from `a`, the machine's passes from `s`, ending
in states that are kept related, with results related by `R`. -/
def Sim {α β : Type} (ρ : Temps) (s : State) (a : AState) (m : M α) (am : AM β)
    (R : α → β → Prop) : Prop :=
  ∀ y a', am.run a = .ok (y, a') → ∃ x s', m.run s = .ok (x, s') ∧ Kept ρ s s' a' ∧ R x y

theorem Sim.bind {α β γ δ : Type} {ρ : Temps} {s : State} {a : AState} {m : M α} {am : AM β}
    {k : α → M γ} {ak : β → AM δ} {R : α → β → Prop} {R' : γ → δ → Prop}
    (h1 : Sim ρ s a m am R)
    (h2 : ∀ x y s' a', Kept ρ s s' a' → R x y → Sim ρ s' a' (k x) (ak y) R') :
    Sim ρ s a (m >>= k) (am >>= ak) R' := by
  intro z a2 h
  rw [AM.run_bind] at h
  split at h
  · rename_i y a1 hy
    obtain ⟨x, s1, hx, k1, hR⟩ := h1 y a1 hy
    obtain ⟨w, s2, hw, k2, hR'⟩ := h2 x y s1 a1 k1 hR z a2 h
    exact ⟨w, s2, by rw [M.run_bind, hx]; exact hw, k1.trans k2, hR'⟩
  · cases h

theorem Sim.ret {α β : Type} {ρ : Temps} {s : State} {a : AState} {x : α} {y : β}
    {R : α → β → Prop} (r : Rel ρ s a) (h : R x y) : Sim ρ s a (Pure.pure x) (Pure.pure y) R := by
  intro y' a' e
  simp only [AM.run_pure, Except.ok.injEq, Prod.mk.injEq] at e
  obtain ⟨rfl, rfl⟩ := e
  exact ⟨x, s, rfl, Kept.refl r, h⟩

theorem Sim.fails {α β : Type} {ρ : Temps} {s : State} {a : AState} {m : M α} {e : Rule}
    {R : α → β → Prop} : Sim ρ s a m (MonadExcept.throw e) R := by
  intro y a' h
  cases h

theorem Sim.fails_bind {α β γ : Type} {ρ : Temps} {s : State} {a : AState} {m : M α} {e : Rule}
    {k : γ → AM β} {R : α → β → Prop} : Sim ρ s a m (MonadExcept.throw e >>= k) R := by
  intro y a' h
  rw [AM.run_bind, AM.run_throw] at h
  cases h

theorem Sim.mono {α β : Type} {ρ : Temps} {s : State} {a : AState} {m : M α} {am : AM β}
    {R R' : α → β → Prop} (h : Sim ρ s a m am R) (hR : ∀ x y, R x y → R' x y) :
    Sim ρ s a m am R' := by
  intro y a' e
  obtain ⟨x, s', hx, k, hr⟩ := h y a' e
  exact ⟨x, s', hx, k, hR x y hr⟩

theorem Sim.cond_right {α β : Type} {ρ : Temps} {s : State} {a : AState} {c : Prop} [Decidable c]
    {m : M α} {am1 am2 : AM β} {R : α → β → Prop}
    (h1 : c → Sim ρ s a m am1 R) (h2 : ¬c → Sim ρ s a m am2 R) :
    Sim ρ s a m (if c then am1 else am2) R := by
  split
  · exact h1 ‹_›
  · exact h2 ‹_›

theorem Sim.forM {α : Type} {ρ : Temps} {f : α → M PUnit} {g : α → AM PUnit} :
    ∀ (xs : List α) {s : State} {a : AState},
    (∀ x ∈ xs, ∀ s a, Rel ρ s a → Sim ρ s a (f x) (g x) (fun _ _ => True)) → Rel ρ s a →
    Sim ρ s a (xs.forM f) (xs.forM g) (fun _ _ => True)
  | [], s, a, _, r => by
    exact Sim.ret r trivial
  | x :: xs, s, a, h, r => by
    exact Sim.bind (h x (List.mem_cons_self ..) s a r) fun _ _ s1 a1 k1 _ =>
      Sim.forM xs (fun y hy => h y (List.mem_cons_of_mem _ hy)) k1.rel

theorem Sim.forM_array {α : Type} {ρ : Temps} {f : α → M PUnit} {g : α → AM PUnit}
    (xs : Array α) {s : State} {a : AState}
    (h : ∀ x ∈ xs.toList, ∀ s a, Rel ρ s a → Sim ρ s a (f x) (g x) (fun _ _ => True))
    (r : Rel ρ s a) : Sim ρ s a (xs.forM f) (xs.forM g) (fun _ _ => True) := by
  rw [Array.forM_eq_list, Array.forM_eq_list]
  exact Sim.forM xs.toList h r

theorem Sim.cond {α β : Type} {ρ : Temps} {s : State} {a : AState} {c : Prop} [Decidable c]
    {m1 m2 : M α} {am1 am2 : AM β} {R : α → β → Prop}
    (h1 : c → Sim ρ s a m1 am1 R) (h2 : ¬c → Sim ρ s a m2 am2 R) :
    Sim ρ s a (if c then m1 else m2) (if c then am1 else am2) R := by
  split
  · exact h1 ‹_›
  · exact h2 ‹_›

/-- A rule of the checker that the machine does not have. -/
theorem Sim.guard {α β : Type} {ρ : Temps} {s : State} {a : AState} {c : Prop} [Decidable c]
    {m : M α} {am : AM β} {e : Rule} {R : α → β → Prop} (h : ¬c → Sim ρ s a m am R) :
    Sim ρ s a m ((if c then (MonadExcept.throw e : AM PUnit) else Pure.pure PUnit.unit) >>= fun _ => am) R := by
  intro y a' hr
  by_cases hc : c
  · simp only [hc, ite_true, AM.run_bind, AM.run_throw] at hr
    cases hr
  · simp only [hc, ite_false, AM.run_bind, AM.run_pure] at hr
    exact h hc y a' hr

theorem localAt_Sim {ρ : Temps} {s : State} {a : AState} {f : Func} {x : Int} (r : Rel ρ s a) :
    Sim ρ s a (localAt f x) (Checker.localAt f x) (· = ·) := by
  intro l a' h
  obtain ⟨rfl, hm⟩ := localAt_sim h
  exact ⟨l, s, hm s, Kept.refl r, rfl⟩

theorem resolve_Sim {ρ : Temps} {c : Ctx} {s0 s : State} {a : AState} {p : Place}
    (K : Kept ρ s0 s a) : Sim ρ s a (resolve c.f p) (Checker.resolve c p) (TRel (kidOf s0 ρ) (pathOf s0)) := by
  intro T a' h
  obtain ⟨rfl, t, hm, ht⟩ := resolve_sim K.rel h
  exact ⟨t, s, hm, Kept.refl K.rel, by rw [← kidOf_eq K.skel, ← pathOf_eq K.skel]; exact ht⟩

theorem mustHold_Sim {ρ : Temps} {kid : Key → Option Nat} {hp : Nat → Option Path} {s : State} {a : AState} {t : Target}
    {T : ATarget} (r : Rel ρ s a) (ht : TRel kid hp t T) :
    Sim ρ s a (mustHold t) (Checker.mustHold T) (fun _ _ => True) := by
  intro u a' h
  obtain ⟨rfl, hm⟩ := mustHold_sim r ht h
  exact ⟨(), s, hm, Kept.refl r, trivial⟩

theorem read_Sim {ρ : Temps} {kid : Key → Option Nat} {hp : Nat → Option Path} {c : Ctx} {s : State} {a : AState}
    {t : Target} {T : ATarget} (r : Rel ρ s a) (ht : TRel kid hp t T) :
    Sim ρ s a (mustHold t) (Checker.read c T) (fun _ _ => True) := by
  intro u a' h
  obtain ⟨hm, r'⟩ := read_sim r ht h
  exact ⟨(), s, hm, Kept.refl r', trivial⟩

theorem write_Sim {ρ : Temps} {c : Ctx} {s0 s : State} {a : AState} {t : Target} {T : ATarget}
    (K : Kept ρ s0 s a) (ht : TRel (kidOf s0 ρ) (pathOf s0) t T) :
    Sim ρ s a (write c.prog c.f t) (Checker.write c T) (fun _ _ => True) := by
  intro u a' h
  obtain ⟨s', hm, k⟩ := write_sim K.rel (by rw [kidOf_eq K.skel, pathOf_eq K.skel]; exact ht) h
  exact ⟨(), s', hm, k, trivial⟩

theorem change_Sim {ρ : Temps} {c : Ctx} {s0 s : State} {a : AState} {t : Target} {T : ATarget}
    (K : Kept ρ s0 s a) (ht : TRel (kidOf s0 ρ) (pathOf s0) t T) :
    Sim ρ s a (change c.prog c.f t) (Checker.change c T) (fun _ _ => True) := by
  intro u a' h
  obtain ⟨s', hm, k⟩ := change_sim K.rel (by rw [kidOf_eq K.skel, pathOf_eq K.skel]; exact ht) h
  exact ⟨(), s', hm, k, trivial⟩

theorem use_Sim {ρ : Temps} {c : Ctx} {s : State} {a : AState} {o : Operand} (r : Rel ρ s a) :
    Sim ρ s a (use c.prog c.f o) (Checker.use c o) (fun _ _ => True) := by
  intro u a' h
  obtain ⟨s', hm, k⟩ := use_sim r h
  exact ⟨(), s', hm, k, trivial⟩

theorem useSource_Sim {ρ : Temps} {c : Ctx} {s : State} {a : AState} {o : Operand} (r : Rel ρ s a) :
    Sim ρ s a (use c.prog c.f o) (Checker.useSource c o) (fun _ _ => True) := by
  intro u a' h
  obtain ⟨s', hm, k⟩ := useSource_sim r h
  exact ⟨(), s', hm, k, trivial⟩

theorem give_Sim {ρ : Temps} {c : Ctx} {s : State} {a : AState} {o : Operand} (r : Rel ρ s a) :
    Sim ρ s a (give c.prog c.f o) (Checker.give c o) (fun _ _ => True) := by
  intro u a' h
  obtain ⟨s', hm, k⟩ := give_sim r h
  exact ⟨(), s', hm, k, trivial⟩

theorem TRel.elem {kid : Key → Option Nat} {hp : Nat → Option Path} {t : Target} {T : ATarget} (limit : Nat)
    (h : TRel kid hp t T) : TRel kid hp t.elem (T.elem limit) := by
  obtain ⟨⟨w, hw, hwp, hwt, hwr⟩, hv⟩ := h
  refine ⟨⟨{ w with path := w.path.extend limit [.elem], rel := w.rel.map fun (k, xs) => (k, xs ++ [.elem]) },
    List.mem_map.mpr ⟨w, hw, rfl⟩, ?_, ?_, ?_⟩, hv⟩
  · exact APath.extend_has limit [.elem] hwp
  · exact hwt
  · intro d ys hr
    cases h1 : w.rel with
    | none => rw [h1] at hr; cases hr
    | some r1 =>
      obtain ⟨k1, xs⟩ := r1
      rw [h1] at hr
      simp only [Option.map_some, Option.some.injEq, Prod.mk.injEq] at hr
      obtain ⟨rfl, rfl⟩ := hr
      obtain ⟨p, hp1, htp⟩ := hwr d xs h1
      refine ⟨p, hp1, ?_⟩
      simp only [Target.asLoan, Target.elem] at htp ⊢
      rw [htp]
      simp

end CbModel.Proof
