(function(){
  var d=document;d.documentElement.className+=' js';
  function picked(b){var s=b.querySelector('span'),was=s.textContent;s.textContent=b.getAttribute('data-ok');b.classList.add('ok');setTimeout(function(){s.textContent=was;b.classList.remove('ok')},1600)}
  function byHand(b,t){t.focus();t.select();try{if(d.execCommand('copy'))picked(b)}catch(e){}}
  d.addEventListener('click',function(e){
    var b=e.target.closest?e.target.closest('.cp'):null;if(!b)return;
    var t=d.getElementById(b.getAttribute('data-for'));if(!t)return;
    if(navigator.clipboard&&navigator.clipboard.writeText){navigator.clipboard.writeText(t.value).then(function(){picked(b)},function(){byHand(b,t)})}else{byHand(b,t)}
  });
  // on paper every line and answer is open; the ones that were shut fold back after
  var shut=[];
  addEventListener('beforeprint',function(){shut=[].slice.call(d.querySelectorAll('details:not([open])'));shut.forEach(function(x){x.open=true})});
  addEventListener('afterprint',function(){shut.forEach(function(x){x.open=false});shut=[]});
})();
