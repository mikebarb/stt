package summary

import "strings"

// Chunk is one unit of the map pass.
type Chunk struct {
    Index int
    Text  string
    Words int
}

// Split cuts sections into chunks of about chunkWords words, always on a
// section boundary so no sentence is broken. Each chunk after the first
// repeats up to overlapWords words from the end of the previous chunk so an
// argument crossing a seam is visible in full to one of the two calls.
func Split(sections []string, chunkWords, overlapWords int) []Chunk {
    if len(sections) == 0 {
        return nil
    }
    if chunkWords <= 0 {
        chunkWords = DefaultChunkWords
    }
    if overlapWords < 0 {
        overlapWords = 0
    }

    var out []Chunk
    start := 0
    for start < len(sections) {
        words := 0
        end := start
        for end < len(sections) {
            w := countWords(sections[end])
            if words > 0 && words+w > chunkWords {
                break
            }
            words += w
            end++
        }
        if end == start {
            end = start + 1
            words = countWords(sections[start])
        }

        out = append(out, Chunk{
            Index: len(out) + 1,
            Text:  strings.Join(sections[start:end], " "),
            Words: words,
        })
        if end >= len(sections) {
            break
        }

        next := end
        carry := 0
        for next > start+1 && carry+countWords(sections[next-1]) <= overlapWords {
            next--
            carry += countWords(sections[next])
        }
        if next <= start {
            next = start + 1
        }
        start = next
    }
    return out
}