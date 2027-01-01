package models

// Allocated twice for every file: larger values slow down queries on many small files.
const FILE_BUFFER_SIZE = 64 * 1024
