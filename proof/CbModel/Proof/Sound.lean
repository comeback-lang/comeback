import CbModel.Proof.Terminators

/-!
# The theorem: every function the checker accepts is safe

Where the checker accepts a function, every state a run of the machine reaches is at a block
with a summary that stands for it, from which the rest of the block passes the checker's
rules and leads within the summaries. From such a state the machine's next step meets no
error, and every state it goes to is again such a state.
-/

namespace CbModel.Proof

open CbModel CbModel.Mir
open CbModel.Checker (Key APath Way ALoan AState Ctx AM ATarget Rule AMade Succs)

/-! ## What acceptance gives -/

theorem accepts_facts {prog : Program} {f : Func} (h : Checker.accepts prog f = true) :
    Checker.outsideOf prog f = none ∧
      Checker.closed (Checker.context prog f)
        (Checker.analyze (Checker.context prog f) (Checker.fuel (Checker.context prog f))) = true := by
  unfold Checker.accepts Checker.verdict at h
  cases ho : Checker.outsideOf prog f with
  | some w => simp [ho] at h
  | none =>
    refine ⟨rfl, ?_⟩
    simp only [ho] at h
    cases hc : Checker.closed (Checker.context prog f)
        (Checker.analyze (Checker.context prog f) (Checker.fuel (Checker.context prog f))) with
    | true => rfl
    | false =>
      simp only [hc, Bool.false_eq_true, ite_false] at h
      split at h
      · rename_i heq
        split at heq <;> cases heq
      · cases h

theorem outsideFunc_none {prog : Program} {f : Func} (h : Checker.outsideOf prog f = none) :
    outsideFunc prog f = none := by
  unfold Checker.outsideOf at h
  cases ho : outsideFunc prog f with
  | none => rfl
  | some w => simp [ho] at h

/-! ## The invariant -/

/-- A state of the machine that the checker vouches for: it is at a block with a summary
that stands for it, and from that summary the rest of the block passes the checker's rules
and leads within the summaries. -/
def Vouched (c : Ctx) (ann : Array (Option AState)) (s : State) : Prop :=
  ∃ blk a succs, c.f.blocks[s.block]? = some blk ∧ Rel noTemps s a ∧
    Checker.runList c blk.term (blk.stmts.toList.drop s.index) a = .ok succs ∧
    Checker.within c ann succs = true

/-- What a step of the machine may lead to from a vouched state: a vouched state, the end
of the run, and never an error. -/
def NextOk (c : Ctx) (ann : Array (Option AState)) : Next → Prop
  | .go s' => Vouched c ann s'
  | .stop => True
  | .fail _ => False

theorem within_mem {c : Ctx} {ann : Array (Option AState)} {succs : Succs}
    (h : Checker.within c ann succs = true) {b : Nat} {a : AState} (hm : (b, a) ∈ succs) :
    b < c.f.blocks.size ∧ ∃ a', ann[b]? = some (some a') ∧ a.le a' = true := by
  unfold Checker.within at h
  have hb := List.all_eq_true.mp h (b, a) hm
  simp only [Bool.and_eq_true, decide_eq_true_eq] at hb
  obtain ⟨h1, h2⟩ := hb
  refine ⟨h1, ?_⟩
  split at h2
  · rename_i a' he
    exact ⟨a', he, h2⟩
  · cases h2

/-- A state at the start of a block, whose summary stands for it, is vouched for. -/
theorem enter {c : Ctx} {ann : Array (Option AState)} (hc : Checker.closed c ann = true)
    {b : Nat} {a a' : AState} {s : State} (hb : b < c.f.blocks.size)
    (hann : ann[b]? = some (some a')) (hle : a.le a' = true) (r : Rel noTemps s a)
    (hs : s.block = b) (hi : s.index = 0) : Vouched c ann s := by
  unfold Checker.closed at hc
  simp only [Bool.and_eq_true, List.all_eq_true, List.mem_range] at hc
  have hbc := hc.2 b hb
  unfold Checker.blockClosed at hbc
  have hblk : c.f.blocks[b]? = some c.f.blocks[b] := Array.getElem?_eq_getElem hb
  rw [hann, hblk] at hbc
  simp only at hbc
  split at hbc
  · rename_i succs hrun
    refine ⟨c.f.blocks[b], a', succs, by rw [hs]; exact hblk, Rel.mono r hle, ?_, hbc⟩
    rw [hi, List.drop_zero]
    exact hrun
  · cases hbc

/-- From a vouched state, the machine's next step meets no error and leads only to vouched
states. -/
theorem step_ok {c : Ctx} {ann : Array (Option AState)} (hout : outsideFunc c.prog c.f = none)
    (hc : Checker.closed c ann = true) {s : State} (v : Vouched c ann s) :
    ∀ n ∈ step c.prog c.f s, NextOk c ann n := by
  obtain ⟨blk, a, succs, hblk, r, hrun, hwin⟩ := v
  unfold step
  rw [hout]
  simp only [hblk]
  cases hst : blk.stmts[s.index]? with
  | some st =>
    simp only []
    have hst2 : blk.stmts.toList[s.index]? = some st := by simpa using hst
    obtain ⟨hlt, hget⟩ := List.getElem?_eq_some_iff.mp hst2
    rw [List.drop_eq_getElem_cons hlt, hget] at hrun
    simp only [Checker.runList] at hrun
    split at hrun
    · rename_i u a' hst'
      obtain ⟨s', hm, r', hb⟩ := statement_sim r hst'
      simp only [andThen, hm]
      intro n hn
      rw [List.mem_singleton] at hn
      subst hn
      exact ⟨blk, a', succs, by simp only [hb]; exact hblk, r'.reloc _ _, hrun, hwin⟩
    · cases hrun
  | none =>
    simp only []
    have hst2 : blk.stmts.toList[s.index]? = none := by simpa using hst
    rw [List.drop_of_length_le (List.getElem?_eq_none_iff.mp hst2)] at hrun
    simp only [Checker.runList] at hrun
    intro n hn
    have hn' := terminator_sim r hrun n hn
    cases n with
    | go s' =>
      obtain ⟨hi, a', hm, r'⟩ := hn'
      obtain ⟨hb, a'', hann, hle⟩ := within_mem hwin hm
      exact enter hc hb hann hle r' rfl hi
    | stop => trivial
    | fail e => exact hn'

/-- Every state a run reaches is vouched for. -/
theorem reaches_vouched {c : Ctx} {ann : Array (Option AState)}
    (hout : outsideFunc c.prog c.f = none) (hc : Checker.closed c ann = true) :
    ∀ s, Reaches c.prog c.f s → Vouched c ann s := by
  intro s hr
  induction hr with
  | start =>
    have hc' := hc
    unfold Checker.closed at hc'
    simp only [Bool.and_eq_true, decide_eq_true_eq] at hc'
    obtain ⟨⟨h0, hann⟩, _⟩ := hc'
    split at hann
    · rename_i a0 he
      exact enter hc h0 he hann (Rel.start c.f) rfl rfl
    · cases hann
  | next _ hmem ih => exact step_ok hout hc ih _ hmem

/-! ## The theorem -/

/-- The theorem of part 1: every function the checker accepts, in any program, is safe. -/
theorem sound : Sound Checker.accepts := by
  intro prog f hacc
  obtain ⟨hout, hc⟩ := accepts_facts hacc
  have hof := outsideFunc_none hout
  intro s hr e he
  exact step_ok (c := Checker.context prog f) hof hc
    (reaches_vouched (c := Checker.context prog f) hof hc s hr) _ he

end CbModel.Proof
