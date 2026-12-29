# The gate fails by chance on work that waits for a withdrawn report

`TestMoreWorkWaitsOnceTheDeveloperWithdrewTheSource/a_report_that_came_back` in `internal/landing` fails now and then,
on code that is right. So the gate can send back a session whose work has nothing to do with it. This failed 4 times in
40 on a laptop, and once in a run of all tests:

    go test ./internal/landing -count=40 -run TestMoreWorkWaitsOnceTheDeveloperWithdrewTheSource

    guard_test.go:125: the job is landed, want that its work waits:

`Repo.Removal` tells commits apart by author, second and subject. In this test, the session's commit that deletes the
report and the developer's later one both have the subject `chore: change files` and the same author. Where both come
within one second, they count as the same commit.

The test should pass each time while the code is right, and still fail where work lands for a report that the developer
withdrew.
