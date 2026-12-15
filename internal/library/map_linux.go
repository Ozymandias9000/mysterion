package library

import "syscall"

// populateFlag reads the whole file in with the mapping, for files read end to end.
const populateFlag = syscall.MAP_POPULATE
