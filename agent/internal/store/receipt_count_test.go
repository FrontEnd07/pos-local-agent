package store

import("context";"encoding/json";"testing")

func TestPendingReceiptCountExcludesShiftEvents(t *testing.T){
 s:=newTestStore(t);ctx:=context.Background()
 for _,event:=range []Operation{{"open","shift","open",json.RawMessage(`{}`)},{"sale","shift","order",json.RawMessage(`{}`)},{"close","shift","close",json.RawMessage(`{}`)}}{
  if err:=s.AppendOperation(ctx,event);err!=nil{t.Fatal(err)}
 }
 count,err:=s.PendingReceiptCount(ctx);if err!=nil||count!=1{t.Fatalf("count=%d err=%v",count,err)}
 if err=s.FinishOperation(ctx,"sale",nil);err!=nil{t.Fatal(err)}
 count,err=s.PendingReceiptCount(ctx);if err!=nil||count!=0{t.Fatalf("count=%d err=%v",count,err)}
}
