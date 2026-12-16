/-!
# The form the model reads

`cb` gives the model the MIR of a program as JSON, written by `mir.JSON` in
`internal/mir/json.go`. The form carries its name and a version. The model reads one
version and refuses any other, so that a change to the form is made on both sides at once.
-/

namespace CbModel

/-- The name of the form, which the JSON gives in its field `format`. -/
def formatName : String := "comeback-mir"

/-- The version of the form that this model reads, which the JSON gives in its field
`version`. -/
def formatVersion : Nat := 2

end CbModel
