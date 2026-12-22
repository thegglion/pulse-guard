const assert=require('node:assert/strict')
const fs=require('node:fs')
const vm=require('node:vm')
const load=file=>fs.readFileSync(__dirname+'/../internal/shield/'+file+'.js','utf8')
const review=vm.runInNewContext(load('risk')+';pulseReview')
const raw='0x095ea7b3'+'0'.repeat(24)+'1'.repeat(40)+'f'.repeat(64)
const tx={method:'eth_sendTransaction',params:[{data:raw}]}
const text=x=>{const r=review(x);return [r.title,...r.lines].join(' ')}
assert.match(text(tx),/НЕОГРАНИЧЕННЫЙ/)
assert.match(text('0xa22cb465'+raw.slice(10,74)+'0'.repeat(63)+'1'),/всей коллекции/)
assert.match(text('0xa22cb465'+raw.slice(10,74)+'0'.repeat(64)),/отзыв/)
assert.match(text({primaryType:'Permit',message:{value:'4'}}),/право списания/)
assert.match(text({method:'eth_signTypedData_v4',params:['0xab',JSON.stringify({primaryType:'PermitSingle',message:{details:{amount:String((1n<<160n)-1n)}}})]}),/НЕОГРАНИЧЕННЫЙ/)
assert.match(text({primaryType:'PermitBatchTransferFrom',message:{permitted:[{amount:'1'},{amount:'2'}]}}),/Permit2/)
assert.match(text({authorizationList:[]}),/7702/)
for(const input of [null,'','bad',raw.slice(0,-1),raw+'0'.repeat(64),{value:1e30}]){
 assert.equal(review(input).level,1)
}
async function run(){
 const forwarded=[]
 const provider={request(x){forwarded.push(x);return 'mock'}}
 let approve=false
 const page={ethereum:provider,confirm:()=>approve}
 const ctx=vm.createContext({window:page,location:{origin:'https://test.invalid'}})
 const script="(()=>{'use strict';"+load('risk')+'\n'+load('watch')+'\n})()'
 assert.equal(vm.runInContext(script,ctx),'active')
 assert.equal(vm.runInContext(script,ctx),'active')
 await assert.rejects(provider.request(tx),{code:4001})
 assert.equal(forwarded.length,0)
 const read={method:'eth_chainId'}
 await provider.request(read)
 assert.equal(forwarded[0],read)
 approve=true
 assert.equal(await provider.request(tx),'mock')
 assert.equal(forwarded[1],tx)
 assert.equal(forwarded.length,2)
 console.log('Approval, NFT, typed data, delegation, invalid payloads, rejection and forwarding OK')
}
run().catch(e=>{console.error(e);process.exitCode=1})
