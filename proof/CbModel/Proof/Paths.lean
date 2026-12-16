import CbModel.Proof.Monad

/-!
# Paths

What the checker knows of a path, and how it relates to the paths of the machine: a place a
loan may reach is known exactly, or only by the start of its path.
-/

namespace CbModel.Proof

open CbModel CbModel.Mir CbModel.Checker

/-! ## Overlapping and covering -/

theorem overlapSteps_append_right (xs ys zs : List Step) :
    overlapSteps xs (ys ++ zs) = true → overlapSteps xs ys = true := by
  induction xs generalizing ys with
  | nil => intro _; cases ys <;> rfl
  | cons x xs ih =>
    intro h
    cases ys with
    | nil => cases xs <;> rfl
    | cons y ys =>
      simp only [List.cons_append, overlapSteps, Bool.and_eq_true] at h ⊢
      exact ⟨h.1, ih ys h.2⟩

theorem overlapSteps_append_left (xs ys zs : List Step) :
    overlapSteps (xs ++ zs) ys = true → overlapSteps xs ys = true := by
  induction xs generalizing ys with
  | nil => intro _; cases ys <;> rfl
  | cons x xs ih =>
    intro h
    cases ys with
    | nil => rfl
    | cons y ys =>
      simp only [List.cons_append, overlapSteps, Bool.and_eq_true] at h ⊢
      exact ⟨h.1, ih ys h.2⟩

theorem Step.apart_self (a : Step) : a.apart a = false := by
  cases a <;> simp [Step.apart]

/-- Two places reached from one place overlap as the steps after it do. -/
theorem overlapSteps_common (ps xs ys : List Step) :
    overlapSteps (ps ++ xs) (ps ++ ys) = overlapSteps xs ys := by
  induction ps with
  | nil => rfl
  | cons p ps ih => simp only [List.cons_append, overlapSteps, Step.apart_self, Bool.not_false, Bool.true_and, ih]

theorem coverSteps_overlap (xs ys : List Step) :
    coverSteps xs ys = true → overlapSteps xs ys = true := by
  induction xs generalizing ys with
  | nil => intro _; cases ys <;> rfl
  | cons x xs ih =>
    intro h
    cases ys with
    | nil => simp [coverSteps] at h
    | cons y ys =>
      simp only [coverSteps, overlapSteps, Bool.and_eq_true] at h ⊢
      refine ⟨?_, ih ys h.2⟩
      have := h.1
      cases x <;> cases y <;> simp_all [Step.same, Step.apart]

theorem Path.covers_overlaps {p q : Path} (h : p.covers q = true) : p.overlaps q = true := by
  simp only [Path.covers, Path.overlaps, Bool.and_eq_true] at h ⊢
  exact ⟨h.1, coverSteps_overlap _ _ h.2⟩

theorem Step.apart_comm (a b : Step) : a.apart b = b.apart a := by
  cases a <;> cases b <;> simp only [Step.apart]
  exact bne_comm

theorem overlapSteps_comm (xs ys : List Step) : overlapSteps xs ys = overlapSteps ys xs := by
  induction xs generalizing ys with
  | nil => cases ys <;> rfl
  | cons x xs ih =>
    cases ys with
    | nil => rfl
    | cons y ys => simp only [overlapSteps, Step.apart_comm x y, ih ys]

theorem Path.overlaps_comm (p q : Path) : p.overlaps q = q.overlaps p := by
  simp only [Path.overlaps, overlapSteps_comm p.steps q.steps]
  rw [BEq.comm]

/-- Places reached by further steps from places that do not overlap do not overlap. -/
theorem Path.overlaps_extend {p q : Path} {xs ys : List Step}
    (h : Path.overlaps { root := p.root, steps := p.steps ++ xs } { root := q.root, steps := q.steps ++ ys } = true) :
    p.overlaps q = true := by
  simp only [Path.overlaps, Bool.and_eq_true] at h ⊢
  exact ⟨h.1, overlapSteps_append_right _ _ _ (overlapSteps_append_left _ _ _ h.2)⟩

theorem coverSteps_append (xs ys zs : List Step) :
    coverSteps xs ys = true → coverSteps xs (ys ++ zs) = true := by
  induction xs generalizing ys with
  | nil => intro _; rfl
  | cons x xs ih =>
    intro h
    cases ys with
    | nil => simp [coverSteps] at h
    | cons y ys =>
      simp only [List.cons_append, coverSteps, Bool.and_eq_true] at h ⊢
      exact ⟨h.1, ih ys h.2⟩

theorem coverSteps_length (xs ys : List Step) : coverSteps xs ys = true → xs.length ≤ ys.length := by
  induction xs generalizing ys with
  | nil => intro _; simp
  | cons x xs ih =>
    intro h
    cases ys with
    | nil => simp [coverSteps] at h
    | cons y ys =>
      simp only [coverSteps, Bool.and_eq_true] at h
      simpa using ih ys h.2

/-! ## Places a loan may reach -/

/-- The paths of the machine an `APath` stands for: its path, where it is exact, and every
path that starts with it otherwise. -/
def _root_.CbModel.Checker.APath.has (ap : APath) (q : Path) : Prop :=
  if ap.exact then q = ap.path else q.root = ap.path.root ∧ ap.path.steps <+: q.steps

theorem APath.has_root {ap : APath} {q : Path} (h : ap.has q) : q.root = ap.path.root := by
  unfold APath.has at h
  split at h
  · rw [h]
  · exact h.1

theorem APath.has_prefix {ap : APath} {q : Path} (h : ap.has q) : ap.path.steps <+: q.steps := by
  unfold APath.has at h
  split at h
  · rw [h]; exact List.prefix_refl _
  · exact h.2

theorem APath.has_exact {ap : APath} {q : Path} (h : ap.has q) (e : ap.exact = true) : q = ap.path := by
  unfold APath.has at h
  simp only [e, ite_true] at h
  exact h

theorem APath.has_of_exact {ap : APath} (e : ap.exact = true) : ap.has ap.path := by
  unfold APath.has
  simp [e]

theorem APath.has_length {ap : APath} {q : Path} (h : ap.has q) :
    ap.path.steps.length ≤ q.steps.length :=
  (APath.has_prefix h).length_le

/-- A path that overlaps one an `APath` stands for overlaps the path of the `APath`. -/
theorem APath.overlaps_of_has_right {ap : APath} {q r : Path} (h : ap.has q)
    (o : r.overlaps q = true) : r.overlaps ap.path = true := by
  obtain ⟨zs, hz⟩ := APath.has_prefix h
  simp only [Path.overlaps, Bool.and_eq_true, beq_iff_eq] at o ⊢
  refine ⟨o.1.trans (APath.has_root h), ?_⟩
  rw [← hz] at o
  exact overlapSteps_append_right _ _ _ o.2

theorem APath.overlaps_of_has_left {ap : APath} {q r : Path} (h : ap.has q)
    (o : q.overlaps r = true) : ap.path.overlaps r = true := by
  obtain ⟨zs, hz⟩ := APath.has_prefix h
  simp only [Path.overlaps, Bool.and_eq_true, beq_iff_eq] at o ⊢
  refine ⟨(APath.has_root h).symm.trans o.1, ?_⟩
  rw [← hz] at o
  exact overlapSteps_append_left _ _ _ o.2

theorem APath.overlaps_of_has {ap bp : APath} {q r : Path} (hq : ap.has q) (hr : bp.has r)
    (o : q.overlaps r = true) : ap.path.overlaps bp.path = true :=
  APath.overlaps_of_has_right hr (APath.overlaps_of_has_left hq o)

theorem APath.within_has {a b : APath} {q : Path} (w : a.within b = true) (h : a.has q) : b.has q := by
  unfold APath.within at w
  split at w
  · rename_i e
    simp only [Bool.and_eq_true, beq_iff_eq] at w
    have hq := APath.has_exact h w.1
    unfold APath.has
    simp [e, hq, w.2]
  · rename_i e
    simp only [Bool.and_eq_true, beq_iff_eq] at w
    unfold APath.has
    simp only [e, Bool.false_eq_true, ite_false]
    refine ⟨(APath.has_root h).trans w.1, ?_⟩
    exact (List.isPrefixOf_iff_prefix.mp w.2).trans (APath.has_prefix h)

theorem APath.extend_has {ap : APath} {q : Path} (limit : Nat) (steps : List Step) (h : ap.has q) :
    (ap.extend limit steps).has { q with steps := q.steps ++ steps } := by
  unfold APath.extend
  by_cases e : ap.exact = true
  · have hq := APath.has_exact h e
    subst hq
    simp only [e, Bool.not_true, Bool.false_eq_true, ite_false]
    split
    · unfold APath.has; simp
    · unfold APath.has
      simp only [Bool.false_eq_true, ite_false]
      exact ⟨by simp, List.take_prefix _ _⟩
  · simp only [e, Bool.not_false, ite_true]
    have he : ap.exact = false := by simpa using e
    unfold APath.has at h ⊢
    simp only [he, Bool.false_eq_true, ite_false] at h ⊢
    exact ⟨h.1, h.2.trans (List.prefix_append _ _)⟩

end CbModel.Proof
