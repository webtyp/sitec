package sitec

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"path/filepath"

	"webtyp.com/font"
)

const mediaTypeTTF = "font/ttf"

// writeDeclaredFonts writes the four faces of d at the root of the site, through the compiler's FS: a
// project served from memory gets them in memory, never as files. A relative Dir() hangs from RootDir. A
// face this compiler already wrote with the same bytes is not written again. A missing face is an error
// that names the file. c.mu must be held.
func (c *Compiler) writeDeclaredFonts(d font.Declaration) error {
	dir := d.Dir()
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(c.RootDir, dir)
	}
	for s := font.Regular; s <= font.BoldItalic; s++ {
		name := d.Family().Face(s) + ".ttf"
		face, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return fmt.Errorf("font face %s: %w", name, err)
		}
		if c.alreadyWritten(name, face) {
			continue
		}
		if err := c.writeLocked(name, face, mediaTypeTTF); err != nil {
			return fmt.Errorf("font face %s: %w", name, err)
		}
	}
	return nil
}

// alreadyWritten says whether the last direct artifact at outPath has these bytes. c.mu must be held.
func (c *Compiler) alreadyWritten(outPath string, content []byte) bool {
	at := path.Join("/", outPath)
	for i := len(c.directArtifacts) - 1; i >= 0; i-- {
		if c.directArtifacts[i].Path == at {
			return bytes.Equal(c.directArtifacts[i].Content, content)
		}
	}
	return false
}

// fontOutputPaths returns the four destination paths for the current root fonts, or nil.
func (c *Compiler) fontOutputPaths() []string {
	c.fontsMu.RLock()
	d := c.fonts
	c.fontsMu.RUnlock()
	if d.Family() == "" {
		return nil
	}
	out := make([]string, 0, 4)
	for s := font.Regular; s <= font.BoldItalic; s++ {
		out = append(out, filepath.Join(c.OutputDir, d.Family().Face(s)+".ttf"))
	}
	return out
}

func (c *Compiler) setFonts(d font.Declaration) {
	c.fontsMu.Lock()
	c.fonts = d
	c.fontsMu.Unlock()
}

// appFamily is the family the root project declares in Fonts(), or empty.
func (c *Compiler) appFamily() font.Family {
	c.fontsMu.RLock()
	defer c.fontsMu.RUnlock()
	return c.fonts.Family()
}
