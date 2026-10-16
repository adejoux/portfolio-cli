package sync

import (
 "context"
 "os"
 "testing"

 "github.com/example/portfolio-cli/internal/config"
)

func TestRemoteCollectionPlanPrunesOrphanEpic(t *testing.T) {
 cfg:=config.Default()
 cfg.Remotes["test"]=config.Remote{Type:"gitlab",URL:"http://127.0.0.1:1",GroupPath:"group",TokenEnv:"PORTFOLIO_TEST_MISSING_TOKEN"}
 t.Setenv("PORTFOLIO_TEST_MISSING_TOKEN","test-token")
 // No network request is needed: the tracked epic no longer has a local owner.
 collections:=map[string]CollectionSnapshot{
  "epic:missing":{Key:"epic:missing",Kind:CollectionEpic,LocalID:"missing",RemoteID:"gid://gitlab/WorkItem/123"},
 }
 plan,err:=RemoteCollectionPlanWithCollections(context.Background(),cfg,"test",nil,nil,nil,collections)
 if err!=nil {t.Fatal(err)}
 if len(plan.Removed)!=1 || plan.Removed[0]!="epic:missing" {t.Fatalf("removed=%v",plan.Removed)}
 if len(plan.Current)!=0 {t.Fatalf("current=%v",plan.Current)}
}
