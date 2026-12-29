import csv,json,heapq,sys
from pathlib import Path
base=Path(sys.argv[1])
sys.path.insert(0,str(base/'backend/app'))
from models.node import Node
from models.patient import Patient
from models.global_time import GlobalTime
from models.global_heap import GlobalHeap
Node.environment="development"
stations=[("Reception","fixed",[5],1,[1]),("Triage","fixed",[3],2,[2,3]),("Doctor","fixed",[10],3,[3]),("X-ray","binomial",[1,1],2,[])]
# The capacity experiment uses one sequential visit to each station.
if len(sys.argv)>2:
    slots=list(map(int,sys.argv[2]))
    assert len(slots)==4 and min(slots)>0 and sum(slots)==8
    stations=[(name,dist,params,n,[i+1] if i<3 else [])
              for i,((name,dist,params,_,_),n) in enumerate(zip(stations,slots))]
nodes=[Node(i,"priority queue","",actors,name.lower(),dist,params,out,[],priority_type="acuity") for i,(name,dist,params,actors,out) in enumerate(stations)]
loader=Node(-1,"queue",None,1,"patient_loader","fixed",[0],[0])
levels={}
for row in csv.DictReader(open(base/'backend/app/patient_csv/sample_ED_input.csv')):
    row['start_time']=len(levels)*int(sys.argv[3]) if len(sys.argv)>3 else 0
    levels[row['patient_id']]=int(row['patient_acuity'])
    loader.put_patient_in_node(Patient(row))
frames={}
while GlobalHeap.heap:
    ev=heapq.heappop(GlobalHeap.heap)
    GlobalTime.time=ev.get_event_time()
    Node.node_dict[ev.get_node_id()].handle_finished_patient(ev.get_node_resource_id())
    frames[GlobalTime.time]=[dict(waiting=[int(p.get_id()) for p in n.queue],active=[int(r.curr_patient.get_id()) for r in n.resource_dict.values() if r.curr_patient]) for n in nodes]
print(json.dumps(dict(levels=levels,stations=[dict(name=a,distribution=b+"("+", ".join(map(str,c))+")",actors=d,links=e) for a,b,c,d,e in stations],frames=[dict(time=t,states=frame) for t,frame in frames.items()])))
