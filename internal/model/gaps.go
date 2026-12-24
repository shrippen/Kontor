package model

// Gaps is why a library may hold more than Kontor knows of it.
type Gaps struct {
	Partial bool     // never read, the last reading failed, or new folders wait to be read
	Shut    Shut     // folders nobody may look into, as the owner is told
	Unread  []string // folders of albums or books that could not be read in full
	Behind  bool     // Kontor changes files, or has and did not read them again
}

// Known says whether all is known. Who says that there is nothing to see or
// to do asks this.
func (g Gaps) Known() bool { return g.NamesKnown() && len(g.Unread) == 0 }

// NamesKnown says whether all files and folders are known. That one could not
// be read does not hide its name, so lists of names ask only this.
func (g Gaps) NamesKnown() bool { return !g.Partial && !g.Behind && len(g.Shut) == 0 }
