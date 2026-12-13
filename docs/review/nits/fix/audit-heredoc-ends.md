# Nits: fix/audit-heredoc-ends

- 1 fixed [doc-says-new-behavior-works]: _strip_heredocs said the end word is read "as bash reads it", which held only for some words; it now names the words _heredoc leaves alone, the (( form among the arithmetic exceptions, and the test's "cheaply" holds since the cut opener is read on from the cut
