# Nits: fix/roi-over-100-files

- 1 fixed [case-fix-newly-reaches-test]: readFiles took a null page or an empty file as an empty list, which its doc said was an error, and no test tried either
- 2 fixed [exception-not-named-with-rule]: the -prs rule left out GitHub's 3000-file limit and the stderr warning, named only in the -files bullet and not in the Makefile comment
- 3 fixed [paginated-fetch-default-page-size]: the file-list fetch used GitHub's 30 files a page, not 100
- 4 fixed [test-literal-copies-named-type]: kinds_test.go's pr() helper still spelled out the anonymous struct that is now File
- 5 fixed [exception-not-named-with-rule]: the re-check found the -prs bullet still left out the 3000-file limit its fix commit said it named
