import CbModel.Proof.Calls

/-!
# Terminators: where a block ends, the checker's rules follow the machine

A return, a call, a branch and the other terminators: where the checker's terminator passes
from a summary that stands for a state of the machine, the machine's terminator meets no
error, and every state it goes on to has a summary among the checker's successors that stands
for it.
-/

namespace CbModel.Proof

open CbModel CbModel.Mir
open CbModel.Checker (Key APath Way ALoan AState Ctx AM ATarget Rule AMade Succs)

set_option linter.unusedSimpArgs false

/-! ## Returns -/

theorem returns_sim {f : Func} {s : State} {a a' : AState} {u : Unit}
    (r : Rel noTemps s a) (h : (Checker.returns f).run a = .ok (u, a')) :
    ∃ s', (returns f).run s = .ok ((), s') := by
  suffices hs : ∃ s', (returns f).run s = .ok ((), s') ∧ True from
    (let ⟨s', h, _⟩ := hs; ⟨s', h⟩)
  unfold Checker.returns at h
  unfold returns
  simp only [AM.run_bind, AM.run_get] at h
  rw [← Array.forIn_toList] at h
  rw [← Array.forIn_toList] at h
  refine exists_bind_ok ⟨s, s, rfl, ?_⟩
  simp only []
  rw [← Array.forIn_toList, ← Array.forIn_toList]
  split at h
  · rename_i v1 a1 h1
    refine exists_bind_ok ?_
    refine forIn_sim_goal (fun _ _ _ s' a' => s' = s ∧ a' = a) ?step1 ⟨rfl, rfl⟩ h1 ?rest1
    case step1 =>
      intro x rest bm ba s' a' ⟨hs, ha⟩ res a'' hx
      subst hs ha
      by_cases hneg : x < 0
      · simp only [hneg, ite_true, AM.run_bind, AM.run_throw] at hx
        cases hx
      · simp only [hneg, ite_false, AM.run_ite] at hx
        split at hx
        · simp only [AM.run_bind, AM.run_throw] at hx
          cases hx
        · rename_i hc
          simp only [AM.run_pure, Except.ok.injEq, Prod.mk.injEq] at hx
          obtain ⟨rfl, rfl⟩ := hx
          have he : (s'.empty.any fun x' => x'.root == x.toNat) = false := by
            rw [Bool.eq_false_iff]
            intro he
            obtain ⟨e, hes, heq⟩ := List.any_eq_true.mp he
            exact hc (List.any_eq_true.mpr ⟨e, r.empty e hes, heq⟩)
          refine ⟨(), (), s', rfl, ?_, rfl, rfl⟩
          simp [hneg, he]
    case rest1 =>
      rintro _ s1 ⟨rfl, rfl⟩
      split at h
      · rename_i v2 a2 h2
        refine exists_bind_ok ?_
        refine forIn_sim_goal (fun _ _ _ s' a' => s' = s1 ∧ a' = a1) ?step2 ⟨rfl, rfl⟩ h2
          (fun _ s' _ => ⟨s', rfl, trivial⟩)
        case step2 =>
          intro x rest bm ba s' a' ⟨hs, ha⟩ res a'' hx
          subst hs ha
          simp only [AM.run_bind] at hx
          split at hx
          · rename_i l a3 h3
            obtain ⟨rfl, hl⟩ := localAt_sim h3
            simp only [AM.run_ite] at hx
            split at hx
            · rename_i hlr
              split at hx
              · simp only [AM.run_bind, AM.run_throw] at hx
                cases hx
              · rename_i A hA
                split at hx
                · simp only [AM.run_bind, AM.run_throw] at hx
                  cases hx
                · rename_i hc
                  simp only [AM.run_pure, Except.ok.injEq, Prod.mk.injEq] at hx
                  obtain ⟨rfl, rfl⟩ := hx
                  have hAm := List.mem_of_find?_eq_some hA
                  have hAk : A.key = .holder x.toNat := by
                    have := List.find?_some hA
                    simpa using this
                  simp only [Bool.or_eq_true, not_or, Bool.not_eq_true] at hc
                  obtain ⟨L, hL⟩ := r.present A hAm hc.1
                  have has := r.loans A hAm L hL
                  rw [hAk, keyLoan_holder] at hL
                  obtain ⟨⟨w, hw, hwp, _⟩, _⟩ := has
                  have he : (s'.empty.any fun e => e.overlaps L.path) = false := by
                    rw [Bool.eq_false_iff]
                    intro he
                    obtain ⟨e, hes, heo⟩ := List.any_eq_true.mp he
                    exact (Bool.eq_false_iff.mp hc.2) (List.any_eq_true.mpr ⟨e, r.empty e hes,
                      List.any_eq_true.mpr ⟨w, hw, APath.overlaps_of_has_right hwp heo⟩⟩)
                  refine ⟨(), (), s', rfl, ?_, rfl, rfl⟩
                  simp only [M.run_bind, hl]
                  simp [hlr, hL, he]
            · rename_i hlr
              simp only [AM.run_pure, Except.ok.injEq, Prod.mk.injEq] at hx
              obtain ⟨rfl, rfl⟩ := hx
              refine ⟨(), (), s', rfl, ?_, rfl, rfl⟩
              simp only [M.run_bind, hl]
              simp [hlr]
          · cases hx
      · cases h
  · cases h

/-! ## Where a terminator leads -/

/-- Where the machine is plays no part in what a summary stands for. -/
theorem Rel.reloc {ρ : Temps} {s : State} {a : AState} (r : Rel ρ s a) (b i : Nat) :
    Rel ρ { s with block := b, index := i } a :=
  ⟨r.empty, r.loans, r.present, r.entry, r.fresh, r.apart⟩

theorem ebind_ok_inv {ε α β : Type} {x : Except ε α} {f : α → Except ε β} {y : β}
    (h : (x >>= f) = .ok y) : ∃ v, x = .ok v ∧ f v = .ok y := by
  cases x with
  | error e => cases h
  | ok v => exact ⟨v, rfl, h⟩

/-- A step of the machine meets no error, and every state it goes to starts a block, with a
summary among the checker's successors that stands for it. -/
def OkNext (succs : Succs) : Next → Prop
  | .go s' => s'.index = 0 ∧ ∃ a', (s'.block, a') ∈ succs ∧ Rel noTemps s' a'
  | .stop => True
  | .fail _ => False

theorem OkNext.mono {l l' : Succs} (hl : ∀ x ∈ l, x ∈ l') : ∀ {n : Next}, OkNext l n → OkNext l' n
  | .go _, ⟨h0, a', hm, r⟩ => ⟨h0, a', hl _ hm, r⟩
  | .stop, _ => trivial
  | .fail _, h => h.elim

theorem goTo_ok {b : Int} {s : State} {a : AState} {l : Succs} (r : Rel noTemps s a)
    (h : Checker.goTo b a = .ok l) : OkNext l (goTo b s) := by
  unfold Checker.goTo at h
  unfold goTo
  by_cases hb : b < 0
  · simp [hb] at h
  · simp only [hb, ite_false, Except.ok.injEq] at h ⊢
    subst h
    exact ⟨rfl, a, List.mem_singleton_self _, r.reloc _ _⟩

theorem unwinds_ok {t : Term} {s : State} {a : AState} {l : Succs} (r : Rel noTemps s a)
    (h : Checker.unwinds t a = .ok l) : OkNext l (unwinds t s) := by
  unfold Checker.unwinds at h
  unfold unwinds
  by_cases hu : t.unwind == 0
  · simp only [hu, ite_true]
    trivial
  · simp only [hu, Bool.false_eq_true, ite_false] at h ⊢
    exact goTo_ok r h

theorem stores_sim {c : Ctx} : ∀ (ds : List Place) {s : State} {a a' : AState} {u : PUnit},
    Rel noTemps s a → (ds.forM fun d => Checker.store c d none .value).run a = .ok (u, a') →
    ∃ s', (ds.forM fun d => store c.prog c.f d .value).run s = .ok ((), s') ∧ Rel noTemps s' a'
  | [], s, a, a', u, r, h => by
    simp only [List.forM, AM.run_pure, Except.ok.injEq, Prod.mk.injEq] at h
    obtain ⟨-, rfl⟩ := h
    exact ⟨s, rfl, r⟩
  | d :: ds, s, a, a', u, r, h => by
    simp only [List.forM] at h ⊢
    obtain ⟨v, a1, h1, h2⟩ := AM.bind_ok h
    obtain ⟨s1, hm1, r1, -⟩ := store_sim r MadeRel.value h1
    obtain ⟨s2, hm2, r2⟩ := stores_sim ds r1 h2
    exact ⟨s2, by rw [M.run_bind, hm1]; exact hm2, r2⟩

theorem switch_ok {bs : List Int} {s : State} {a : AState} (r : Rel noTemps s a) :
    ∀ {acc succs : Succs},
    bs.foldlM (fun acc b => do return acc ++ (← Checker.goTo b a)) acc = .ok succs →
    (∀ x ∈ acc, x ∈ succs) ∧ ∀ b ∈ bs, OkNext succs (goTo b s) := by
  induction bs with
  | nil =>
    intro acc succs h
    simp only [List.foldlM_nil, except_pure, Except.ok.injEq] at h
    subst h
    exact ⟨fun _ hx => hx, fun _ hb => by cases hb⟩
  | cons b bs ih =>
    intro acc succs h
    simp only [List.foldlM_cons] at h
    obtain ⟨acc', h1, h2⟩ := ebind_ok_inv h
    obtain ⟨l, hl, h1⟩ := ebind_ok_inv h1
    simp only [except_pure, Except.ok.injEq] at h1
    subst h1
    obtain ⟨hsub, hrest⟩ := ih h2
    refine ⟨fun x hx => hsub x (List.mem_append_left _ hx), ?_⟩
    intro b' hb'
    rcases List.mem_cons.mp hb' with rfl | hb'
    · exact OkNext.mono (fun x hx => hsub x (List.mem_append_right _ hx)) (goTo_ok r hl)
    · exact hrest b' hb'

theorem terminator_sim {c : Ctx} {t : Term} {s : State} {a : AState} {succs : Succs}
    (r : Rel noTemps s a) (h : Checker.terminator c t a = .ok succs) :
    ∀ n ∈ terminator c.prog c.f t s, OkNext succs n := by
  unfold Checker.terminator at h
  unfold terminator
  cases hk : t.kind <;> simp only [hk] at h ⊢
  case goto =>
    intro n hn
    rw [List.mem_singleton] at hn
    subst hn
    exact goTo_ok r h
  case branch =>
    obtain ⟨⟨u, a1⟩, h1, h⟩ := ebind_ok_inv h
    obtain ⟨l1, hl1, h⟩ := ebind_ok_inv h
    obtain ⟨l2, hl2, h⟩ := ebind_ok_inv h
    simp only [except_pure, Except.ok.injEq] at h
    subst h
    obtain ⟨s1, hm1, k1⟩ := use_sim r h1
    simp only [andThen, hm1]
    intro n hn
    simp only [List.mem_cons, List.mem_nil_iff, or_false] at hn
    rcases hn with rfl | rfl
    · exact OkNext.mono (fun x hx => List.mem_append_left _ hx) (goTo_ok k1.rel hl1)
    · exact OkNext.mono (fun x hx => List.mem_append_right _ hx) (goTo_ok k1.rel hl2)
  case «return» =>
    obtain ⟨⟨u, a1⟩, h1, h⟩ := ebind_ok_inv h
    obtain ⟨s1, hm1⟩ := returns_sim r h1
    simp only [andThen, hm1]
    intro n hn
    rw [List.mem_singleton] at hn
    subst hn
    trivial
  case call =>
    obtain ⟨⟨u, a1⟩, h1, h⟩ := ebind_ok_inv h
    obtain ⟨⟨u2, a2⟩, h2, h⟩ := ebind_ok_inv h
    obtain ⟨l1, hl1, h⟩ := ebind_ok_inv h
    obtain ⟨l2, hl2, h⟩ := ebind_ok_inv h
    simp only [except_pure, Except.ok.injEq] at h
    subst h
    obtain ⟨s1, hm1, r1⟩ := callArgs_sim r h1
    rw [Array.forM_eq_list] at h2
    obtain ⟨s2, hm2, r2⟩ := stores_sim t.dests.toList r1 h2
    simp only [andThen, hm1, Array.forM_eq_list, hm2]
    intro n hn
    simp only [List.mem_append, List.mem_cons, List.mem_nil_iff, or_false] at hn
    rcases hn with rfl | rfl
    · exact OkNext.mono (fun x hx => List.mem_append_left _ hx) (goTo_ok r2 hl1)
    · exact OkNext.mono (fun x hx => List.mem_append_right _ hx) (unwinds_ok r1 hl2)
  case assert =>
    obtain ⟨⟨u, a2⟩, h1, h⟩ := ebind_ok_inv h
    obtain ⟨l1, hl1, h⟩ := ebind_ok_inv h
    obtain ⟨l2, hl2, h⟩ := ebind_ok_inv h
    simp only [except_pure, Except.ok.injEq] at h
    subst h
    obtain ⟨v, a1, hx, hy⟩ := AM.bind_ok h1
    obtain ⟨s1, hm1, k1⟩ := use_sim r hx
    obtain ⟨s2, hm2, k2⟩ := use_sim k1.rel hy
    simp only [andThen, M.run_bind, hm1, hm2]
    intro n hn
    simp only [List.mem_cons, List.mem_nil_iff, or_false] at hn
    rcases hn with rfl | rfl
    · exact OkNext.mono (fun x hx => List.mem_append_left _ hx) (goTo_ok k2.rel hl1)
    · exact OkNext.mono (fun x hx => List.mem_append_right _ hx) (unwinds_ok k2.rel hl2)
  case panic =>
    obtain ⟨⟨u, a1⟩, h1, h⟩ := ebind_ok_inv h
    obtain ⟨s1, hm1, k1⟩ := use_sim r h1
    simp only [andThen, hm1]
    intro n hn
    rw [List.mem_singleton] at hn
    subst hn
    exact unwinds_ok k1.rel h
  case switch =>
    obtain ⟨⟨u, a1⟩, h1, h⟩ := ebind_ok_inv h
    obtain ⟨s1, hm1, k1⟩ := use_sim r h1
    simp only [andThen, hm1]
    intro n hn
    obtain ⟨b, hb, rfl⟩ := List.mem_map.mp hn
    exact (switch_ok k1.rel h).2 b hb
  case find =>
    obtain ⟨⟨T, a1⟩, hdo, h⟩ := ebind_ok_inv h
    obtain ⟨T', a0, h0, hr1⟩ := AM.bind_ok hdo
    obtain ⟨rfl, t', hmr, ht⟩ := resolve_sim r h0
    obtain ⟨u1, a0', h0', hr2⟩ := AM.bind_ok hr1
    obtain ⟨hmh, r0⟩ := read_sim r ht h0'
    obtain ⟨u2, a1', h2, hr3⟩ := AM.bind_ok hr2
    obtain ⟨s1, hmu, k1⟩ := use_sim r0 h2
    simp only [AM.run_pure, Except.ok.injEq, Prod.mk.injEq] at hr3
    obtain ⟨rfl, rfl⟩ := hr3
    have hm : (do
        let m ← resolve c.f t.a.place
        mustHold m
        use c.prog c.f t.x
        pure m : M Target).run s = .ok (t', s1) := by
      simp only [M.run_bind, hmr, hmh, hmu, M.run_pure]
    simp only [andThen, hm]
    cases hd : t.dests[0]? with
    | none =>
      simp only [hd] at h
      cases h
    | some d =>
      simp only [hd] at h ⊢
      obtain ⟨⟨u3, a2⟩, h3, h⟩ := ebind_ok_inv h
      obtain ⟨l1, hl1, h⟩ := ebind_ok_inv h
      obtain ⟨l2, hl2, h⟩ := ebind_ok_inv h
      simp only [except_pure, Except.ok.injEq] at h
      subst h
      have hM : MadeRel (kidOf s1 noTemps) (pathOf s1) (.stands t'.elem) (.stands (T'.elem c.limit)) :=
        MadeRel.stands (by rw [kidOf_eq k1.skel, pathOf_eq k1.skel]; exact TRel.elem c.limit ht)
      obtain ⟨s2, hm2, r2, -⟩ := store_sim k1.rel hM h3
      simp only [andThen, hm2]
      intro n hn
      simp only [List.mem_append, List.mem_cons, List.mem_nil_iff, or_false] at hn
      rcases hn with rfl | rfl
      · exact OkNext.mono (fun x hx => List.mem_append_left _ hx) (goTo_ok r2 hl1)
      · exact OkNext.mono (fun x hx => List.mem_append_right _ hx) (goTo_ok k1.rel hl2)
  all_goals
    first
    | (intro n hn; rw [List.mem_singleton] at hn; subst hn; trivial)
    | cases h

end CbModel.Proof
