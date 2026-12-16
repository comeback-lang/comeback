import CbModel.Checker

/-!
# Running the machine and the checker

What running an action of the machine (`M`) or of the checker (`AM`) gives, step by step, so
that the proofs can follow the two side by side. Nothing here is about ownership.
-/

namespace CbModel.Proof

open CbModel CbModel.Mir CbModel.Checker

deriving instance ReflBEq, LawfulBEq for Step
deriving instance ReflBEq, LawfulBEq for Path
deriving instance ReflBEq, LawfulBEq for Key
deriving instance ReflBEq, LawfulBEq for APath
deriving instance ReflBEq, LawfulBEq for Span
deriving instance ReflBEq, LawfulBEq for Site

theorem ifPos {α : Sort _} {c : Prop} [Decidable c] {x y : α} (h : c) : (if c then x else y) = x := by
  simp [h]

theorem ifNeg {α : Sort _} {c : Prop} [Decidable c] {x y : α} (h : ¬c) : (if c then x else y) = y := by
  simp [h]

@[simp] theorem except_pure {ε α : Type} (x : α) : (pure x : Except ε α) = .ok x := rfl

/-! ## The machine -/

@[simp] theorem M.run_throw {α : Type} (e : Error) (s : State) : (throw e : M α).run s = .error e := rfl
@[simp] theorem M.run_get (s : State) : (get : M State).run s = .ok (s, s) := rfl
@[simp] theorem M.run_pure {α : Type} (x : α) (s : State) : (pure x : M α).run s = .ok (x, s) := rfl
@[simp] theorem M.run_modify (f : State → State) (s : State) :
    (modify f : M Unit).run s = .ok ((), f s) := rfl

@[simp] theorem M.run_bind {α β : Type} (x : M α) (f : α → M β) (s : State) :
    (x >>= f).run s = (match x.run s with
      | .ok (v, s') => (f v).run s'
      | .error e => .error e) := by
  simp only [StateT.run_bind]
  cases x.run s <;> rfl

@[simp] theorem M.run_ite {α : Type} (c : Prop) [Decidable c] (x y : M α) (s : State) :
    (if c then x else y).run s = if c then x.run s else y.run s := by
  split <;> rfl

theorem M.bind_of {α β : Type} {x : M α} {f : α → M β} {s s1 : State} {v : α}
    {r : Except Error (β × State)} (h1 : x.run s = .ok (v, s1)) (h2 : (f v).run s1 = r) :
    (x >>= f).run s = r := by
  rw [M.run_bind, h1]
  exact h2

/-! ## The checker -/

@[simp] theorem AM.run_throw {α : Type} (e : Rule) (a : AState) : (throw e : AM α).run a = .error e := rfl
@[simp] theorem AM.run_get (a : AState) : (get : AM AState).run a = .ok (a, a) := rfl
@[simp] theorem AM.run_pure {α : Type} (x : α) (a : AState) : (pure x : AM α).run a = .ok (x, a) := rfl
@[simp] theorem AM.run_modify (f : AState → AState) (a : AState) :
    (modify f : AM Unit).run a = .ok ((), f a) := rfl

@[simp] theorem AM.run_bind {α β : Type} (x : AM α) (f : α → AM β) (a : AState) :
    (x >>= f).run a = (match x.run a with
      | .ok (v, a') => (f v).run a'
      | .error e => .error e) := by
  simp only [StateT.run_bind]
  cases x.run a <;> rfl

@[simp] theorem AM.run_ite {α : Type} (c : Prop) [Decidable c] (x y : AM α) (a : AState) :
    (if c then x else y).run a = if c then x.run a else y.run a := by
  split <;> rfl

theorem AM.bind_ok {α β : Type} {x : AM α} {f : α → AM β} {a a' : AState} {b : β}
    (h : (x >>= f).run a = .ok (b, a')) :
    ∃ v a1, x.run a = .ok (v, a1) ∧ (f v).run a1 = .ok (b, a') := by
  rw [AM.run_bind] at h
  split at h
  · rename_i v a1 hx
    exact ⟨v, a1, hx, h⟩
  · cases h

/-! ## Loops -/

theorem Array.forM_eq_toList {m : Type → Type} [Monad m] [LawfulMonad m] {α : Type}
    (as : Array α) (f : α → m PUnit) : forM as f = forM as.toList f := by
  rcases as with ⟨l⟩
  simp

theorem Array.forM_eq_list {m : Type → Type} [Monad m] [LawfulMonad m] {α : Type}
    (as : Array α) (f : α → m PUnit) : Array.forM f as = List.forM as.toList f := by
  rcases as with ⟨l⟩
  simp

end CbModel.Proof
