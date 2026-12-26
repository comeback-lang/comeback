package diag

// GoGives is the note of every message on a value that goes to a goroutine, whichever pass
// reports it.
const GoGives = "a goroutine may run on when the function that started it has returned, so `go` gives it what its call needs: a value of a copied type is copied, any other is moved"
