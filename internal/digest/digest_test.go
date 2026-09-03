package digest

import "testing"

func TestSHA256AndNodeID(t *testing.T) {
	d := SHA256([]byte("abc"))
	if d.Kind != KindSHA256 || d.Value != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("got %+v", d)
	}
	id := NodeID([]byte("abc"))
	if id != "sha256:ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatal(id)
	}
	if got, err := FromNodeID(id); err != nil || got != d {
		t.Fatalf("round trip: %v %+v", err, got)
	}
	if _, err := FromNodeID("sha1:abc"); err == nil {
		t.Fatal("bad node id accepted")
	}
}

func TestDigestSet(t *testing.T) {
	d := Digest{Kind: KindGitTreeSHA1, Value: "0123456789abcdef0123456789abcdef01234567"}
	set := d.Set()
	if set["git-tree-sha1"] != d.Value || len(set) != 1 {
		t.Fatal(set)
	}
	back, err := FromSet(set)
	if err != nil || back != d {
		t.Fatal(err, back)
	}
	if _, err := FromSet(map[string]string{"md5": "x"}); err == nil {
		t.Fatal("unknown kind accepted")
	}
	if _, err := FromSet(map[string]string{"sha256": "x", "blake3": "y"}); err == nil {
		t.Fatal("ambiguous set accepted")
	}
}

func TestValidate(t *testing.T) {
	if err := (Digest{Kind: "sha1", Value: "00"}).Validate(); err == nil {
		t.Fatal("unknown kind accepted")
	}
	if err := (Digest{Kind: KindSHA256, Value: "zz"}).Validate(); err == nil {
		t.Fatal("bad hex accepted")
	}
	if err := (Digest{Kind: KindGitTreeSHA1, Value: "0123456789abcdef0123456789abcdef01234567"}).Validate(); err != nil {
		t.Fatal(err)
	}
}
