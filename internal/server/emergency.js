(function(){
  var d=document;d.documentElement.className+=' js';
  function picked(b,t){var was=b.textContent;b.textContent=b.getAttribute('data-ok');setTimeout(function(){b.textContent=was},1600)}
  function byHand(b,t){t.focus();t.select();try{if(d.execCommand('copy'))picked(b,t)}catch(e){}}
  d.addEventListener('click',function(e){
    var b=e.target.closest?e.target.closest('.cp'):null;if(!b)return;
    var t=d.getElementById(b.getAttribute('data-for'));if(!t)return;
    if(navigator.clipboard&&navigator.clipboard.writeText){navigator.clipboard.writeText(t.value).then(function(){picked(b,t)},function(){byHand(b,t)})}else{byHand(b,t)}
  });
})();
