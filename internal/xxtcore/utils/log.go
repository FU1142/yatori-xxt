package utils

import (
	"fmt"
	"time"
)

type LOGLEVEL int

const (
	INFO LOGLEVEL = iota
	DEBUG
)

var NOWLOGLEVEL = INFO

func Print(LOGLEVEL LOGLEVEL, logText ...interface{}) {
	if LOGLEVEL == NOWLOGLEVEL {
		timeStr := time.Now().Format("[2006-01-02 15:04:05] ")
		consoleStr := timeStr + ""
		colorFlag := White
		for _, v := range logText {
			if value, ok := v.(string); ok {
				consoleStr += ColorTxt(colorFlag, value)
			} else if value, ok := v.(int); ok {
				colorFlag = value
			}
		}
		fmt.Println(consoleStr)
	}

}
