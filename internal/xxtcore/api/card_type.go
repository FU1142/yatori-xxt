package api

type CardType string

const (
	Video       CardType = "insertvideo"
	Work        CardType = "work"
	Hyperlink   CardType = "hyperlink"
	Insertlive  CardType = "insertlive"
	Insertbbs   CardType = "insertbbs"
	InsertAudio CardType = "insertaudio"
)
