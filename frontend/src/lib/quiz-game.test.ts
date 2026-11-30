import {test} from 'node:test';
import assert from 'node:assert/strict';
import {emptyGame,gameOutcome} from './quiz-game';
test('speed, full-correct streak and double points never turn a wrong answer into a correct one',()=>{
 const initial=emptyGame();assert.equal(gameOutcome(initial,1,true,0,30).gain,1000);
 const boost={...initial,streak:2,double:true};assert.equal(gameOutcome(boost,1,true,30,30).gain,1200);
 const wrong=gameOutcome(boost,0,true,0,30);assert.equal(wrong.gain,0);assert.equal(wrong.state.streak,0);assert.equal(wrong.state.double,false);
 const partial=gameOutcome(boost,.5,true,0,30);assert.equal(partial.gain,500);assert.equal(partial.state.streak,0);
});
test('shield absorbs exactly one mistake and polls leave accuracy streak unchanged',()=>{
 const s={...emptyGame(),streak:3,shield:true};const protectedResult=gameOutcome(s,0,true,0,30);
 assert.equal(protectedResult.saved,true);assert.equal(protectedResult.state.streak,3);assert.equal(protectedResult.state.shield,false);
 assert.equal(gameOutcome(protectedResult.state,0,true,0,30).state.streak,0);
 assert.equal(gameOutcome(s,0,false,0,30).state.streak,3);
});
