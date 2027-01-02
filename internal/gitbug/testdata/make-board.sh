set -eu
# usage: make.sh <tasker 0.13.3> <new folder> <bundle to write>
tasker=$1; w=$2; out=$3
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null
id() { "$tasker" list --all --color never | sed -n "s/^ *\([a-z][0-9]\): .*$1.*/\1/p" | head -n 1; }
git init -q --bare "$w/remote"
git init -q "$w/one"; cd "$w/one"
git config user.name "Fixture One"; git config user.email one@example.com
git remote add origin "$w/remote"
"$tasker" cat new engine
"$tasker" new "Keep the board" --cat engine -d "The story's description.

It has two paragraphs."
story=$(id "Keep the board")
"$tasker" add "$story" "first subtask" -d "before the edit"
"$tasker" add "$story" "second subtask"
first=$(id "first subtask"); second=$(id "second subtask")
"$tasker" comment "$first" -m "a comment by One"
"$tasker" label "$first" --add keep,drop
"$tasker" label "$first" --remove drop
"$tasker" edit "$first" -t "first subtask, renamed" -d "after the edit"
"$tasker" start "$first"
"$tasker" done "$second"
"$tasker" sync
git init -q "$w/two"; cd "$w/two"
git config user.name "Fixture Two"; git config user.email two@example.com
git remote add origin "$w/remote"
"$tasker" sync
sleep 1
"$tasker" comment "$first" -m "a comment by Two"
cd "$w/one"
sleep 1
"$tasker" label "$first" --add by-one
"$tasker" comment "$first" -m "a second comment by One"
"$tasker" sync
cd "$w/two"; "$tasker" sync
cd "$w/one"; "$tasker" sync
git bundle create -q "$out" refs/tasker/data
