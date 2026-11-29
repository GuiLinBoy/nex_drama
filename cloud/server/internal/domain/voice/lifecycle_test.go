package voice

import "testing"

func TestVoiceCloseoutLifecycle(t *testing.T) {
	assets := []AssetInfo{
		{Code: "C00001-A", Name: "老农"},
		{Code: "C00002-A", Name: "男孩"},
	}
	clips := []ClipInfo{
		{
			ID:          "clip-1",
			Code:        "EP001/Clip00001",
			FinalStatus: "approved",
			SortOrder:   1,
			PromptText: "subject_definitions:\n<Subject 1> 老农 [C00001-A]\n<Subject 2> 男孩 [C00002-A]\n\n" +
				"detailed_description:\n<Subject 1> (S1) 说：<d>[Chinese] 麦子熟了。</d>\n" +
				"<Subject 2> (S2) 笑着说：<d>[Chinese] 爷爷真厉害！</d>",
		},
	}
	voices := []VoiceRecord{
		{CharacterCode: "C00001", AudioMediaID: "m1", Status: "approved"},
	}

	audit := AuditCloseout(clips, assets, voices)
	if len(audit.Characters) != 2 {
		t.Fatalf("expected 2 speaking characters, got %+v", audit.Characters)
	}
	if !audit.Characters[0].Complete || audit.Characters[0].CharacterCode != "C00001" {
		t.Fatalf("expected C00001 complete, got %+v", audit.Characters[0])
	}
	if audit.Characters[1].Complete || audit.Characters[1].State != "extract" || audit.Characters[1].CharacterCode != "C00002" {
		t.Fatalf("expected C00002 extract pending, got %+v", audit.Characters[1])
	}
}
